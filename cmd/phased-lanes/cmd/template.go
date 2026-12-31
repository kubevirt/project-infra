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
	for i, group := range doc.Phases {
		section := phaseSection{Phase: group.Phase, Jobs: laneRows(group.Jobs)}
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
	data.Automatic = laneRows(doc.Automatic)
	data.ManualRequired = laneRows(doc.ManualRequired)
	data.ManualOnly = laneRows(doc.ManualOnly)

	var b bytes.Buffer
	if err := pageTemplate.Execute(&b, data); err != nil {
		return nil, fmt.Errorf("executing the page template: %w", err)
	}
	return b.Bytes(), nil
}

// laneRows converts presubmits into the table rows of the generated page.
func laneRows(jobs []config.Presubmit) []laneRow {
	rows := make([]laneRow, 0, len(jobs))
	for _, job := range jobs {
		rows = append(rows, laneRow{
			Name:              job.Name,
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
