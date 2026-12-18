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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writePageForVerify(t *testing.T, content []byte) string {
	t.Helper()
	page := filepath.Join(t.TempDir(), "phased-lanes.md")
	if err := os.WriteFile(page, content, 0644); err != nil {
		t.Fatalf("writing the page failed: %v", err)
	}
	return page
}

func renderedFixturePage(t *testing.T, outputPath string) []byte {
	t.Helper()
	doc, err := loadLaneDoc("testdata/presubmits-basic.yaml", "kubevirt/kubevirt")
	if err != nil {
		t.Fatalf("loadLaneDoc() failed: %v", err)
	}
	content, err := renderDoc(doc, outputPath)
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	return content
}

func TestRunVerifyPassesOnAFreshPage(t *testing.T) {
	defer restoreFlags(t)
	inputFile = "testdata/presubmits-basic.yaml"
	repoName = "kubevirt/kubevirt"
	outputFile = writePageForVerify(t, nil)
	fresh := renderedFixturePage(t, outputFile)
	if err := os.WriteFile(outputFile, fresh, 0644); err != nil {
		t.Fatalf("writing the page failed: %v", err)
	}

	cmd, out := newTestCommand()
	if err := runVerify(cmd, nil); err != nil {
		t.Fatalf("runVerify() failed: %v", err)
	}
	if !strings.Contains(out.String(), "up to date") {
		t.Errorf("output = %q, want it to contain %q", out.String(), "up to date")
	}
}

func TestRunVerifyFailsOnAStalePage(t *testing.T) {
	defer restoreFlags(t)
	inputFile = "testdata/presubmits-basic.yaml"
	repoName = "kubevirt/kubevirt"
	outputFile = writePageForVerify(t, []byte("stale content\n"))

	cmd, out := newTestCommand()
	err := runVerify(cmd, nil)
	if err == nil {
		t.Fatalf("runVerify() succeeded on a stale page, want error")
	}
	if !strings.Contains(err.Error(), "out of date") {
		t.Errorf("error = %q, want it to contain %q", err, "out of date")
	}
	if !strings.Contains(err.Error(), "make update-phased-lanes-doc") {
		t.Errorf("error = %q, want it to name the regeneration command", err)
	}
	if !strings.Contains(out.String(), "- stale content") {
		t.Errorf("output = %q, want it to contain the diff of the stale page", out.String())
	}
}

func TestRunVerifyFailsOnAMissingPage(t *testing.T) {
	defer restoreFlags(t)
	inputFile = "testdata/presubmits-basic.yaml"
	repoName = "kubevirt/kubevirt"
	outputFile = filepath.Join(t.TempDir(), "missing.md")

	cmd, _ := newTestCommand()
	err := runVerify(cmd, nil)
	if err == nil {
		t.Fatalf("runVerify() succeeded on a missing page, want error")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("error = %q, want it to contain %q", err, "does not exist")
	}
	if !strings.Contains(err.Error(), "make update-phased-lanes-doc") {
		t.Errorf("error = %q, want it to name the regeneration command", err)
	}
}

func TestLineDiffReportsTheChangedRegion(t *testing.T) {
	got := lineDiff([]byte("a\nb\nc\n"), []byte("a\nX\nc\n"), 10)
	want := []string{
		"  ... 1 unchanged leading lines ...",
		"- b",
		"+ X",
		"  ... 1 unchanged trailing lines ...",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("lineDiff() = %q, want %q", got, want)
	}
}

func TestLineDiffCapsTheOutput(t *testing.T) {
	old := []byte(strings.Repeat("old\n", 100))
	new := []byte(strings.Repeat("new\n", 100))

	got := lineDiff(old, new, 5)

	if len(got) != 6 {
		t.Errorf("lineDiff() returned %d lines, want 6 (5 diff lines plus the suppression note)", len(got))
	}
	if !strings.Contains(got[len(got)-1], "suppressed") {
		t.Errorf("lineDiff() = %q, want the last line to report suppressed lines", got)
	}
}
