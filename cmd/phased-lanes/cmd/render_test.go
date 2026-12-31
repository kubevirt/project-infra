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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sigs.k8s.io/prow/pkg/config"
)

func namedLane(name string) config.Presubmit {
	return config.Presubmit{JobBase: config.JobBase{Name: name}}
}

// TestRenderDocGolden renders the rich fixture and compares against the
// committed golden page. To regenerate the golden file run:
//
//	go run ./cmd/phased-lanes update \
//	  --input cmd/phased-lanes/cmd/testdata/presubmits-basic.yaml \
//	  --output cmd/phased-lanes/cmd/testdata/golden-basic.md
func TestRenderDocGolden(t *testing.T) {
	t.Chdir("../../../")

	doc, err := loadLaneDoc("cmd/phased-lanes/cmd/testdata/presubmits-basic.yaml", "kubevirt/kubevirt")
	if err != nil {
		t.Fatalf("loadLaneDoc() failed: %v", err)
	}
	got, err := renderDoc(doc, "cmd/phased-lanes/cmd/testdata/golden-basic.md")
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	want, err := os.ReadFile("cmd/phased-lanes/cmd/testdata/golden-basic.md")
	if err != nil {
		t.Fatalf("reading the golden file failed: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("rendered page differs from the golden file:\n%s",
			strings.Join(lineDiff(want, got, 30), "\n"))
	}
}

func TestRenderDocIsDeterministic(t *testing.T) {
	doc, err := loadLaneDoc("testdata/presubmits-basic.yaml", "kubevirt/kubevirt")
	if err != nil {
		t.Fatalf("loadLaneDoc() failed: %v", err)
	}
	first, err := renderDoc(doc, "docs/phased-lanes.md")
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	second, err := renderDoc(doc, "docs/phased-lanes.md")
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Errorf("renderDoc() is not deterministic")
	}
}

func TestRenderIgnoresImageOnlyChanges(t *testing.T) {
	// Both variants are loaded from the same path so only the job config
	// content differs: a container image bump must not alter the page.
	jobConfigPath := filepath.Join(t.TempDir(), "presubmits.yaml")
	var first []byte
	for _, variant := range []string{"testdata/presubmits-image-a.yaml", "testdata/presubmits-image-b.yaml"} {
		content, err := os.ReadFile(variant)
		if err != nil {
			t.Fatalf("reading %s failed: %v", variant, err)
		}
		if err := os.WriteFile(jobConfigPath, content, 0644); err != nil {
			t.Fatalf("writing the job config failed: %v", err)
		}
		doc, err := loadLaneDoc(jobConfigPath, "kubevirt/kubevirt")
		if err != nil {
			t.Fatalf("loadLaneDoc() on %s failed: %v", variant, err)
		}
		rendered, err := renderDoc(doc, "docs/phased-lanes.md")
		if err != nil {
			t.Fatalf("renderDoc() on %s failed: %v", variant, err)
		}
		if first == nil {
			first = rendered
			continue
		}
		if !bytes.Equal(first, rendered) {
			t.Errorf("an image-only job config change must not alter the rendered page")
		}
	}
}

func TestRenderDocOmitsEmptyLaneSections(t *testing.T) {
	doc := laneDoc{
		Repo:      "kubevirt/kubevirt",
		InputPath: "presubmits.yaml",
		Phases:    []phaseGroup{{Phase: 0, Jobs: []config.Presubmit{namedLane("pull-kubevirt-build")}}},
	}
	content, err := renderDoc(doc, "docs/phased-lanes.md")
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	for _, header := range []string{
		"## Jobs requested on review labels",
		"## Automatic jobs",
		"## Manual-only jobs",
	} {
		if strings.Contains(string(content), header) {
			t.Errorf("page contains %q although no such lanes exist", header)
		}
	}
}

func TestRenderDocWarnsAboutNegativePhases(t *testing.T) {
	doc := laneDoc{
		Repo:      "kubevirt/kubevirt",
		InputPath: "presubmits.yaml",
		Phases:    []phaseGroup{{Phase: -1, Jobs: []config.Presubmit{namedLane("pull-kubevirt-weird")}}},
	}
	content, err := renderDoc(doc, "docs/phased-lanes.md")
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	if !strings.Contains(string(content), "negative phase values") {
		t.Errorf("page does not warn about negative phases:\n%s", content)
	}
}

func TestEscapeTableCell(t *testing.T) {
	if got := escapeTableCell("a|b"); got != `a\|b` {
		t.Errorf("escapeTableCell() = %q, want %q", got, `a\|b`)
	}
	if got := escapeTableCell("docs/.*"); got != "docs/.*" {
		t.Errorf("escapeTableCell() = %q, want %q", got, "docs/.*")
	}
}

func TestRelativeLinkHandlesMixedAbsoluteAndRelativePaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	// Absolute output path with a repo-relative input: the pre-fix code
	// failed in filepath.Rel and fell back to the raw target, so the emitted
	// link resolved below the output directory instead of at the input.
	from := filepath.Join(t.TempDir(), "docs", "page.md")
	target := "github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-presubmits.yaml"

	got := relativeLink(from, target)

	resolved := filepath.Join(filepath.Dir(from), got)
	want := filepath.Join(dir, target)
	if resolved != want {
		t.Errorf("relativeLink() = %q, which resolves to %q from the output directory, want %q",
			got, resolved, want)
	}
}

func TestBlocksMergeLabel(t *testing.T) {
	tests := []struct {
		name       string
		job        config.Presubmit
		kind       laneGroupKind
		firstPhase bool
		want       string
	}{
		{
			name: "optional lane never blocks",
			job:  config.Presubmit{Optional: true},
			want: "no (optional)",
		},
		{
			name: "always run lane blocks every PR",
			job:  config.Presubmit{AlwaysRun: true},
			want: "yes - every PR",
		},
		{
			name: "run_if_changed lane blocks the PRs it ran on",
			job: config.Presubmit{RegexpChangeMatcher: config.RegexpChangeMatcher{
				RunIfChanged: "pkg/.*",
			}},
			want: "yes - auto-triggered on matching files",
		},
		{
			name: "skip_if_only_changed lane blocks the PRs it ran on",
			job: config.Presubmit{RegexpChangeMatcher: config.RegexpChangeMatcher{
				SkipIfOnlyChanged: "docs/.*",
			}},
			want: "yes - auto-triggered unless only those files change",
		},
		{
			name: "manual lane of a later phase blocks once requested",
			job:  config.Presubmit{},
			kind: groupPhase,
			want: "yes - the plugin requests it",
		},
		{
			name:       "manual lane of the first phase blocks only when triggered",
			job:        config.Presubmit{},
			kind:       groupPhase,
			firstPhase: true,
			want:       "yes - needs an explicit /test",
		},
		{
			name: "review label lane blocks once requested",
			job:  config.Presubmit{},
			kind: groupManualRequired,
			want: "yes - requested at lgtm + approved",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := blocksMergeLabel(tc.job, tc.kind, tc.firstPhase); got != tc.want {
				t.Errorf("blocksMergeLabel() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBlocksMergeLabelMarksBranchRestrictedLanes(t *testing.T) {
	jobs := []config.Presubmit{{JobBase: config.JobBase{Name: "release-only"}, AlwaysRun: true}}
	jobs[0].Brancher = config.Brancher{Branches: []string{`release-\d+\.\d+`}}
	if err := config.SetPresubmitRegexes(jobs); err != nil {
		t.Fatalf("SetPresubmitRegexes() failed: %v", err)
	}

	if got := blocksMergeLabel(jobs[0], groupPhase, true); got != "n/a - does not run on main" {
		t.Errorf("blocksMergeLabel() = %q, want %q", got, "n/a - does not run on main")
	}
}

func TestBlockerSummaryGroupsLanesByCondition(t *testing.T) {
	phaseZero := []config.Presubmit{
		{JobBase: config.JobBase{Name: "phase-zero-always"}, AlwaysRun: true},
		{JobBase: config.JobBase{Name: "phase-zero-manual"}},
		{JobBase: config.JobBase{Name: "phase-zero-optional"}, Optional: true},
		{JobBase: config.JobBase{Name: "phase-zero-release-only"}, AlwaysRun: true, Brancher: config.Brancher{Branches: []string{`release-\d+\.\d+`}}},
	}
	// The classifier evaluates branch eligibility, so the regexes must be compiled.
	if err := config.SetPresubmitRegexes(phaseZero); err != nil {
		t.Fatalf("SetPresubmitRegexes() failed: %v", err)
	}
	doc := laneDoc{
		Phases: []phaseGroup{
			{Phase: 0, Jobs: phaseZero},
			{
				Phase: 1,
				Jobs: []config.Presubmit{
					{JobBase: config.JobBase{Name: "phase-one-manual"}},
					{JobBase: config.JobBase{Name: "phase-one-optional"}, Optional: true},
				},
			},
		},
		Automatic: []config.Presubmit{
			{JobBase: config.JobBase{Name: "automatic-fossa"}, AlwaysRun: true},
			{JobBase: config.JobBase{Name: "automatic-path"}, RegexpChangeMatcher: config.RegexpChangeMatcher{RunIfChanged: "pkg/.*"}},
		},
		ManualRequired: []config.Presubmit{{JobBase: config.JobBase{Name: "review-label"}}},
		ManualOnly:     []config.Presubmit{{JobBase: config.JobBase{Name: "optional-manual"}, Optional: true}},
		// An invalid phase annotation does not disable the Prow trigger: the
		// job still runs and still blocks.
		InvalidJobs: []config.Presubmit{{JobBase: config.JobBase{Name: "invalid-always-run"}, AlwaysRun: true}},
	}

	groups, optionalCount := blockerSummary(doc)

	want := []blockerGroup{
		{Description: "Runs on every PR - a failure always blocks", Lanes: []string{"phase-zero-always", "automatic-fossa", "invalid-always-run"}},
		{Description: "Runs on a path condition - a failure blocks the PRs it ran on", Lanes: []string{"automatic-path"}},
		{Description: "Requested by the plugin once the previous phase is green - must pass before merge", Lanes: []string{"phase-one-manual"}},
		{Description: "Requested at `lgtm` + `approved` - must pass before merge", Lanes: []string{"review-label"}},
		{Description: "Only runs on an explicit `/test` - must pass before merge", Lanes: []string{"phase-zero-manual"}},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("blockerSummary() groups = %+v, want %+v", groups, want)
	}
	if optionalCount != 3 {
		t.Errorf("blockerSummary() optionalCount = %d, want 3", optionalCount)
	}
}
