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

package prowjobconfigs

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	yamlv3 "go.yaml.in/yaml/v3"
	"sigs.k8s.io/prow/pkg/config"
)

func TestEditJobConfigPreservesCommentsUnknownFieldsAndUnchangedPodSpecs(t *testing.T) {
	source := []byte(`# retain the document comment
unknown-extension: retain-me
presubmits:
  kubevirt/kubevirt:
  - name: compute
    always_run: false # wait for builds
    optional: true
    annotations:
      phased.kubevirt.io/phase: "1"
    spec:
      containers:
      - image: example.invalid/runner # retain the image TODO
        env:
        - name: TARGET
          value: "k8s-1.38" # retain target formatting
`)

	result, err := EditJobConfig(source, func(jc *config.JobConfig) error {
		job := &jc.PresubmitsStatic[OrgAndRepoForJobConfig][0]
		job.Optional = false
		job.RunBeforeMerge = true
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
	for _, retained := range []string{
		"# retain the document comment", "unknown-extension: retain-me",
		"always_run: false # wait for builds", `phased.kubevirt.io/phase: "1"`,
		"image: example.invalid/runner # retain the image TODO",
		`value: "k8s-1.38" # retain target formatting`,
	} {
		if !strings.Contains(string(result), retained) {
			t.Errorf("lost unrelated YAML content %q:\n%s", retained, result)
		}
	}
	if bytes.Contains(result, []byte("optional: true")) || !bytes.Contains(result, []byte("run_before_merge: true")) {
		t.Errorf("desired merge requirements not applied:\n%s", result)
	}
	if bytes.Contains(result, []byte(`name: ""`)) {
		t.Errorf("rewriting one flag added an unrelated empty container name:\n%s", result)
	}
}

func TestEditJobConfigNoOpIsByteIdenticalAndErrorsProduceNoOutput(t *testing.T) {
	source := []byte("presubmits: {kubevirt/kubevirt: [{name: compute, always_run: false}]} # keep exact bytes\n")
	original := bytes.Clone(source)
	result, err := EditJobConfig(source, func(_ *config.JobConfig) error { return nil })
	if err != nil || !bytes.Equal(result, original) {
		t.Fatalf("no-op edit must be byte-identical: output=%q, error=%v", result, err)
	}
	rejected := errors.New("preflight rejected")

	result, err = EditJobConfig(source, func(jc *config.JobConfig) error {
		jc.PresubmitsStatic[OrgAndRepoForJobConfig][0].AlwaysRun = true
		return rejected
	})

	if !errors.Is(err, rejected) || result != nil || !bytes.Equal(source, original) {
		t.Errorf("failed preflight leaked an edit: output=%q, error=%v", result, err)
	}
	result, err = EditJobConfig([]byte("presubmits: [invalid"), func(_ *config.JobConfig) error { return nil })
	if err == nil || result != nil {
		t.Errorf("malformed YAML accepted: output=%q, error=%v", result, err)
	}
}

func TestOverlayMappingChangesOnlyModeledDifferences(t *testing.T) {
	node := decodeEditNode(t, "keep: original # retain\nremove: true\nflag: true # flag explanation\nextension: untouched\n")

	err := overlayMapping(node, json.RawMessage(`{"keep":"original","remove":true,"flag":true}`),
		json.RawMessage(`{"keep":"original","flag":false,"added":{"phase":"1"}}`))

	if err != nil {
		t.Fatal(err)
	}
	result := renderEditNode(t, node)
	for _, retained := range []string{"keep: original # retain", "flag: false # flag explanation", "extension: untouched", `phase: "1"`} {
		if !strings.Contains(result, retained) {
			t.Errorf("missing expected mapping content %q:\n%s", retained, result)
		}
	}
	if strings.Contains(result, "remove:") {
		t.Errorf("deleted field remains:\n%s", result)
	}
}

func TestOverlaySequenceMatchesNamesBeforeRemovingAndAppendingItems(t *testing.T) {
	node := decodeEditNode(t, "- name: first\n  value: one # first comment\n- name: second\n  value: two # second comment\n")

	err := overlaySequence(node,
		json.RawMessage(`[{"name":"first","value":"one"},{"name":"second","value":"two"}]`),
		json.RawMessage(`[{"name":"second","value":"updated"},{"name":"third","value":"three"}]`))

	if err != nil {
		t.Fatal(err)
	}
	result := renderEditNode(t, node)
	if !strings.Contains(result, "value: updated # second comment") || strings.Contains(result, "first comment") {
		t.Errorf("sequence comments did not follow their named items:\n%s", result)
	}
	if !strings.Contains(result, "name: third") || strings.Contains(result, "name: first") {
		t.Errorf("sequence insertion or deletion failed:\n%s", result)
	}
}

func TestOverlayJSONPreservesScalarStyleAndRejectsSharedAliasEdits(t *testing.T) {
	node := decodeEditNode(t, `"old" # preserve scalar comment`)
	if err := overlayJSON(node, json.RawMessage(`"old"`), json.RawMessage(`"new"`)); err != nil {
		t.Fatal(err)
	}
	if result := renderEditNode(t, node); !strings.Contains(result, `"new" # preserve scalar comment`) {
		t.Errorf("scalar style or comment changed: %s", result)
	}
	alias := &yamlv3.Node{Kind: yamlv3.AliasNode, Value: "shared", Alias: node}

	err := overlayJSON(alias, json.RawMessage(`"old"`), json.RawMessage(`"new"`))

	if err == nil {
		t.Error("editing a shared alias must fail instead of changing other jobs through its anchor")
	}
}

func TestNewYAMLNodesUseBlockStyleAndSequenceIdentityUsesNames(t *testing.T) {
	node, err := yamlNodeFromJSON(json.RawMessage(`{"name":"new","always_run":false}`))
	if err != nil {
		t.Fatal(err)
	}
	result := renderEditNode(t, node)
	if strings.Contains(result, "{") || !strings.Contains(result, "always_run: false") {
		t.Errorf("new mapping must use normal block YAML:\n%s", result)
	}
	if got := sequenceIdentity(json.RawMessage(`{"name":"compute"}`), 3); got != "name:compute" {
		t.Errorf("named sequence identity = %q", got)
	}
	if got := sequenceIdentity(json.RawMessage(`"command argument"`), 3); got != "index:3" {
		t.Errorf("unnamed sequence identity = %q", got)
	}
}

func TestEditJobConfigRejectsSharedAnchorChangesAndDanglingAliases(t *testing.T) {
	source := []byte(`presubmits:
  kubevirt/kubevirt:
  - name: first
    spec: &shared-pod
      containers:
      - image: example.invalid/original
  - name: second
    spec: *shared-pod
`)
	for _, tc := range []struct {
		name string
		edit func(*config.JobConfig) error
	}{
		{name: "change shared definition", edit: func(jc *config.JobConfig) error {
			jc.PresubmitsStatic[OrgAndRepoForJobConfig][0].Spec.Containers[0].Image = "example.invalid/changed"
			return nil
		}},
		{name: "change alias consumer", edit: func(jc *config.JobConfig) error {
			jc.PresubmitsStatic[OrgAndRepoForJobConfig][1].Spec.Containers[0].Image = "example.invalid/changed"
			return nil
		}},
		{name: "remove referenced anchor", edit: func(jc *config.JobConfig) error {
			jc.PresubmitsStatic[OrgAndRepoForJobConfig] = jc.PresubmitsStatic[OrgAndRepoForJobConfig][1:]
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := EditJobConfig(source, tc.edit)

			if err == nil || result != nil {
				t.Errorf("unsafe shared-anchor edit produced output: error=%v, output=%s", err, result)
			}
		})
	}
}

func decodeEditNode(t *testing.T, source string) *yamlv3.Node {
	t.Helper()
	var document yamlv3.Node
	if err := yamlv3.Unmarshal([]byte(source), &document); err != nil {
		t.Fatal(err)
	}
	return document.Content[0]
}

func renderEditNode(t *testing.T, node *yamlv3.Node) string {
	t.Helper()
	var output bytes.Buffer
	encoder := yamlv3.NewEncoder(&output)
	encoder.SetIndent(2)
	encoder.CompactSeqIndent()
	if err := encoder.Encode(node); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	return output.String()
}
