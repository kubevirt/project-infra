/*
 * This file is part of the KubeVirt project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * Copyright the KubeVirt Authors.
 *
 */

package cmd

import (
	"bytes"
	_ "embed"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"kubevirt.io/project-infra/pkg/phased"
	"sigs.k8s.io/prow/pkg/config"
)

// pageTmpl is the Markdown template of the generated page; the layout lives
// in the template, the data comes from pageData.
//
//go:embed page.tmpl
var pageTmpl string

// pageTemplate is the parsed page template; a malformed template panics at
// startup instead of failing on every render.
var pageTemplate = template.Must(template.New("page").Parse(pageTmpl))

// laneRow is one row of a lane table in the generated page.
type laneRow struct {
	Name              string
	BlocksMerge       string
	AlwaysRun         bool
	Optional          bool
	RunIfChanged      string
	SkipIfOnlyChanged string
}

// phaseSection is one status-driven phase block of the generated page.
type phaseSection struct {
	Phase     int
	First     bool
	PrevPhase int
	Jobs      []laneRow
}

// pageData is the data the page template executes with.
type pageData struct {
	Repo             string
	InputName        string
	InputLink        string
	PluginReadmeLink string
	// Blockers groups the merge-blocking lanes by when a failing run blocks.
	Blockers         []blockerGroup
	OptionalCount    int
	Phases           []phaseSection
	Automatic        []laneRow
	ManualRequired   []laneRow
	ManualOnly       []laneRow
	Invalid          []phased.InvalidPhaseAnnotation
	HasNegativePhase bool
}

// renderDoc renders the complete Markdown page for the evaluated lane model.
// outputPath only influences the relative links to the source files.
// The output is deterministic: the same model and paths always render to
// byte-identical content, without timestamps or other volatile data.
func renderDoc(doc laneDoc, outputPath string) ([]byte, error) {
	data := pageData{
		Repo:             doc.Repo,
		InputName:        filepath.Base(doc.InputPath),
		InputLink:        relativeLink(outputPath, doc.InputPath),
		PluginReadmeLink: relativeLink(outputPath, "external-plugins/phased/README.md"),
		Invalid:          doc.Invalid,
	}
	data.Blockers, data.OptionalCount = blockerSummary(doc)
	for i, group := range doc.Phases {
		section := phaseSection{Phase: group.Phase, Jobs: laneRows(group.Jobs, groupPhase, i == 0)}
		if i == 0 {
			section.First = true
		} else {
			section.PrevPhase = doc.Phases[i-1].Phase
		}
		if group.Phase < 0 {
			data.HasNegativePhase = true
		}
		data.Phases = append(data.Phases, section)
	}
	data.Automatic = laneRows(doc.Automatic, groupAutomatic, false)
	data.ManualRequired = laneRows(doc.ManualRequired, groupManualRequired, false)
	data.ManualOnly = laneRows(doc.ManualOnly, groupManualOnly, false)

	var b bytes.Buffer
	if err := pageTemplate.Execute(&b, data); err != nil {
		return nil, fmt.Errorf("executing the page template: %w", err)
	}
	return b.Bytes(), nil
}

// laneGroupKind identifies which lane group a presubmit is rendered in; it
// decides the plain-language merge-blocking condition of a manual job.
type laneGroupKind int

const (
	groupPhase laneGroupKind = iota
	groupAutomatic
	groupManualRequired
	groupManualOnly
)

// mergeBlocking classifies when a lane's run blocks a merge of a
// kubevirt/kubevirt PR.
type mergeBlocking int

const (
	blocksNever mergeBlocking = iota
	blocksNotOnMain
	blocksEveryPR
	blocksOnPaths
	blocksOnceRequested
	blocksWhenTriggered
)

// blocksMergeClass classifies the merge-blocking behavior of a lane on main:
// a lane whose branch conditions exclude main is never required there,
// optional lanes never block, always_run lanes block every PR,
// path-conditioned lanes block every PR they ran on (Prow requires their
// context once present, including forced runs), and manual required lanes
// always block - branch protection requires manually triggered jobs, so
// their status must exist and pass. The plugin never requests the first
// configured phase, so manual lanes there need an explicit trigger.
func blocksMergeClass(job config.Presubmit, kind laneGroupKind, firstPhase bool) mergeBlocking {
	if !job.CouldRun(mainBranch) {
		return blocksNotOnMain
	}
	if job.Optional {
		return blocksNever
	}
	if job.AlwaysRun {
		return blocksEveryPR
	}
	if job.RegexpChangeMatcher.RunIfChanged != "" || job.RegexpChangeMatcher.SkipIfOnlyChanged != "" {
		return blocksOnPaths
	}
	if kind == groupPhase && firstPhase {
		return blocksWhenTriggered
	}
	return blocksOnceRequested
}

// blocksMergeLabel renders the merge-blocking classification as a lane table
// cell in plain language. Every non-optional, main-eligible lane blocks once
// it has a status; the text after "yes -" only describes how the lane runs.
func blocksMergeLabel(job config.Presubmit, kind laneGroupKind, firstPhase bool) string {
	switch blocksMergeClass(job, kind, firstPhase) {
	case blocksNotOnMain:
		return "n/a - does not run on main"
	case blocksNever:
		return "no (optional)"
	case blocksEveryPR:
		return "yes - every PR"
	case blocksOnPaths:
		if job.RegexpChangeMatcher.SkipIfOnlyChanged != "" {
			return "yes - auto-triggered unless only those files change"
		}
		return "yes - auto-triggered on matching files"
	case blocksWhenTriggered:
		return "yes - needs an explicit /test"
	default: // blocksOnceRequested
		if kind == groupManualRequired {
			return "yes - requested at lgtm + approved"
		}
		return "yes - the plugin requests it"
	}
}

// blockerGroup is one bullet of the "Which lanes block a merge?" summary: the
// plain-language condition and the lanes whose failing runs block under it.
type blockerGroup struct {
	Description string
	Lanes       []string
}

// blockerSummary groups all non-optional lanes by when a failing run blocks
// the merge and counts the optional lanes that never block. Lanes whose
// branch conditions exclude main are skipped entirely, and jobs with an
// invalid phase annotation are classified by their Prow trigger, which the
// annotation does not disable. Empty groups are omitted.
func blockerSummary(doc laneDoc) (groups []blockerGroup, optionalCount int) {
	var everyPR, onPaths, onceRequested, reviewLabels, whenTriggered []string
	count := func(job config.Presubmit, kind laneGroupKind, firstPhase bool) {
		switch blocksMergeClass(job, kind, firstPhase) {
		case blocksNotOnMain:
			// never required on main: neither a blocker nor optional here
		case blocksNever:
			optionalCount++
		case blocksEveryPR:
			everyPR = append(everyPR, job.Name)
		case blocksOnPaths:
			onPaths = append(onPaths, job.Name)
		case blocksOnceRequested:
			if kind == groupManualRequired {
				reviewLabels = append(reviewLabels, job.Name)
			} else {
				onceRequested = append(onceRequested, job.Name)
			}
		case blocksWhenTriggered:
			whenTriggered = append(whenTriggered, job.Name)
		}
	}
	for i, group := range doc.Phases {
		for _, job := range group.Jobs {
			count(job, groupPhase, i == 0)
		}
	}
	for _, job := range doc.Automatic {
		count(job, groupAutomatic, false)
	}
	for _, job := range doc.ManualRequired {
		count(job, groupManualRequired, false)
	}
	for _, job := range doc.ManualOnly {
		count(job, groupManualOnly, false)
	}
	for _, job := range doc.InvalidJobs {
		count(job, groupPhase, true)
	}
	for _, group := range []struct {
		description string
		lanes       []string
	}{
		{"Runs on every PR - a failure always blocks", everyPR},
		{"Runs on a path condition - a failure blocks the PRs it ran on", onPaths},
		{"Requested by the plugin once the previous phase is green - must pass before merge", onceRequested},
		{"Requested at `lgtm` + `approved` - must pass before merge", reviewLabels},
		{"Only runs on an explicit `/test` - must pass before merge", whenTriggered},
	} {
		if len(group.lanes) > 0 {
			groups = append(groups, blockerGroup{Description: group.description, Lanes: group.lanes})
		}
	}
	return groups, optionalCount
}

// laneRows converts presubmits into the table rows of the generated page.
func laneRows(jobs []config.Presubmit, kind laneGroupKind, firstPhase bool) []laneRow {
	rows := make([]laneRow, 0, len(jobs))
	for _, job := range jobs {
		rows = append(rows, laneRow{
			Name:              job.Name,
			BlocksMerge:       blocksMergeLabel(job, kind, firstPhase),
			AlwaysRun:         job.AlwaysRun,
			Optional:          job.Optional,
			RunIfChanged:      escapeTableCell(job.RegexpChangeMatcher.RunIfChanged),
			SkipIfOnlyChanged: escapeTableCell(job.RegexpChangeMatcher.SkipIfOnlyChanged),
		})
	}
	return rows
}

// escapeTableCell escapes pipes so a value cannot break the table layout.
func escapeTableCell(value string) string {
	return strings.ReplaceAll(value, "|", `\|`)
}

// relativeLink returns target as a Markdown link target relative to the
// directory of fromFile. Both paths are normalized with filepath.Abs first,
// so mixed absolute and relative inputs also produce a working link.
func relativeLink(fromFile, target string) string {
	from, err := filepath.Abs(fromFile)
	if err != nil {
		return target
	}
	to, err := filepath.Abs(target)
	if err != nil {
		return target
	}
	rel, err := filepath.Rel(filepath.Dir(from), to)
	if err != nil {
		return target
	}
	return filepath.ToSlash(rel)
}
