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
	if strings.Contains(string(content), reviewNodeID) {
		t.Errorf("mermaid chart contains the review-label trigger although no manual jobs exist")
	}
	if !strings.Contains(string(content), "```mermaid") {
		t.Errorf("page lost its mermaid chart")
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

func TestRenderMermaidEscapesLabels(t *testing.T) {
	weird := namedLane(`we"ird<na&me>`)
	weird.Optional = true
	doc := laneDoc{
		Repo:      "kubevirt/kubevirt",
		InputPath: "presubmits.yaml",
		Phases:    []phaseGroup{{Phase: 0, Jobs: []config.Presubmit{weird}}},
	}
	chart, err := renderMermaid(doc)
	if err != nil {
		t.Fatalf("renderMermaid() failed: %v", err)
	}
	for _, want := range []string{"&quot;", "&lt;", "&gt;", "&amp;", "(optional)", subgraphDirection} {
		if !strings.Contains(chart, want) {
			t.Errorf("chart %q does not contain %q", chart, want)
		}
	}
}

func TestValidateMermaid(t *testing.T) {
	validChart := flowchartKind + "\n" +
		"pr_opened[\"PR opened\"]\n" +
		"pr_opened --> phase_0\n" +
		"subgraph phase_0[\"Phase 0 - started by Prow\"]\n" +
		"    " + subgraphDirection + "\n" +
		"    p0_0[\"build\"]\n" +
		"end\n" +
		"phase_0 -->|\"all phase 0 statuses are success\"| phase_1\n" +
		"phase_1[\"Phase 1 - requested by the plugin\"]\n"
	tests := []struct {
		name    string
		chart   string
		wantErr bool
	}{
		{name: "valid chart", chart: validChart, wantErr: false},
		{
			name:    "missing end",
			chart:   strings.Replace(validChart, "end", "", 1),
			wantErr: true,
		},
		{
			name:    "edge to an undefined node",
			chart:   flowchartKind + "\npr_opened[\"a\"]\npr_opened --> missing\n",
			wantErr: true,
		},
		{
			name:    "unbalanced quotes",
			chart:   flowchartKind + "\npr_opened[\"a]\n",
			wantErr: true,
		},
		{
			name:    "line without a node definition",
			chart:   flowchartKind + "\nsome garbage\n",
			wantErr: true,
		},
		{
			name:    "empty chart",
			chart:   flowchartKind + "\n",
			wantErr: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMermaid(tc.chart)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateMermaid() error = %v, wantErr %t", err, tc.wantErr)
			}
		})
	}
}
