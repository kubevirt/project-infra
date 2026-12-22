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
	"testing"

	"sigs.k8s.io/prow/pkg/config"
)

func TestRepoNamePrefix(t *testing.T) {
	tests := []struct {
		repo string
		want string
	}{
		{repo: "kubevirt/kubevirt", want: "pull-kubevirt-"},
		{repo: "kubevirt/project-infra", want: "pull-project-infra-"},
		{repo: "standalone", want: "pull-standalone-"},
	}
	for _, tc := range tests {
		if got := repoNamePrefix(tc.repo); got != tc.want {
			t.Errorf("repoNamePrefix(%q) = %q, want %q", tc.repo, got, tc.want)
		}
	}
}

func TestDiagramLaneName(t *testing.T) {
	tests := []struct {
		name   string
		job    config.Presubmit
		prefix string
		want   string
	}{
		{
			name:   "repo prefix is stripped",
			job:    config.Presubmit{JobBase: config.JobBase{Name: "pull-kubevirt-build"}},
			prefix: "pull-kubevirt-",
			want:   "build",
		},
		{
			name:   "optional lanes are marked",
			job:    config.Presubmit{JobBase: config.JobBase{Name: "pull-kubevirt-build"}, Optional: true},
			prefix: "pull-kubevirt-",
			want:   "build (optional)",
		},
		{
			name:   "names without the prefix stay unchanged",
			job:    config.Presubmit{JobBase: config.JobBase{Name: "build-kubevirt-builder"}},
			prefix: "pull-kubevirt-",
			want:   "build-kubevirt-builder",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := diagramLaneName(tc.job, tc.prefix); got != tc.want {
				t.Errorf("diagramLaneName() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAnyLaneNameHasPrefix(t *testing.T) {
	jobs := []config.Presubmit{
		{JobBase: config.JobBase{Name: "pull-kubevirt-build"}},
		{JobBase: config.JobBase{Name: "other"}},
	}
	if !anyLaneNameHasPrefix(jobs, "pull-kubevirt-") {
		t.Errorf("anyLaneNameHasPrefix() = false, want true for a matching job")
	}
	if anyLaneNameHasPrefix(jobs, "pull-other-") {
		t.Errorf("anyLaneNameHasPrefix() = true, want false without a matching job")
	}
	if anyLaneNameHasPrefix(nil, "pull-kubevirt-") {
		t.Errorf("anyLaneNameHasPrefix() = true for no jobs, want false")
	}
}

func TestMermaidMultilineLabelEscapesAndJoinsLines(t *testing.T) {
	got := mermaidMultilineLabel([]string{`a"b`, "c"})
	want := `"a&quot;b<br/>c"`
	if got != want {
		t.Errorf("mermaidMultilineLabel() = %s, want %s", got, want)
	}
}
