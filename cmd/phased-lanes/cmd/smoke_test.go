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
	"strings"
	"testing"
)

// TestRepoLanePageIsUpToDate renders the repository's real job config and
// compares the result against the committed page. This mirrors what the
// pull-project-infra-check-phased-lanes-doc presubmit enforces on every PR.
func TestRepoLanePageIsUpToDate(t *testing.T) {
	t.Chdir("../../../")

	doc, err := loadLaneDoc(defaultInputFile, defaultRepo)
	if err != nil {
		t.Fatalf("loadLaneDoc() failed: %v", err)
	}
	rendered, err := renderDoc(doc, defaultOutputFile)
	if err != nil {
		t.Fatalf("renderDoc() failed: %v", err)
	}
	existing, err := os.ReadFile(defaultOutputFile)
	if err != nil {
		t.Fatalf("docs/phased-lanes.md is missing; generate it with: make update-phased-lanes-doc (%v)", err)
	}
	if !bytes.Equal(existing, rendered) {
		t.Errorf("docs/phased-lanes.md is stale; regenerate it with: make update-phased-lanes-doc\n%s",
			strings.Join(lineDiff(existing, rendered, 20), "\n"))
	}
}
