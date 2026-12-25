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
	"testing"

	"github.com/spf13/cobra"
)

func restoreFlags(t *testing.T) {
	t.Helper()
	inputFile = defaultInputFile
	repoName = defaultRepo
	outputFile = defaultOutputFile
}

func newTestCommand() (*cobra.Command, *bytes.Buffer) {
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	return cmd, &out
}

func TestRunUpdateWritesTheRenderedPage(t *testing.T) {
	defer restoreFlags(t)
	inputFile = "testdata/presubmits-basic.yaml"
	repoName = "kubevirt/kubevirt"
	outputFile = filepath.Join(t.TempDir(), "phased-lanes.md")

	cmd, _ := newTestCommand()
	if err := runUpdate(cmd, nil); err != nil {
		t.Fatalf("runUpdate() failed: %v", err)
	}
	first, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatalf("reading the written page failed: %v", err)
	}

	if err := runUpdate(cmd, nil); err != nil {
		t.Fatalf("second runUpdate() failed: %v", err)
	}
	second, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatalf("reading the rewritten page failed: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Errorf("running update twice must not change the file")
	}

	doc, err := loadLaneDoc(inputFile, repoName)
	if err != nil {
		t.Fatalf("loadLaneDoc() failed: %v", err)
	}
	want, err := renderDoc(doc, outputFile)
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	if !bytes.Equal(first, want) {
		t.Errorf("written page differs from a direct render")
	}
}
