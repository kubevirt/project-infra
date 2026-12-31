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
	"reflect"
	"strings"
	"testing"

	"kubevirt.io/project-infra/pkg/phased"
	"sigs.k8s.io/prow/pkg/config"
)

func laneNames(jobs []config.Presubmit) []string {
	names := make([]string, 0, len(jobs))
	for _, job := range jobs {
		names = append(names, job.Name)
	}
	return names
}

func TestLoadLaneDocEvaluatesThePluginLaneModel(t *testing.T) {
	doc, err := loadLaneDoc("testdata/presubmits-basic.yaml", "kubevirt/kubevirt")
	if err != nil {
		t.Fatalf("loadLaneDoc() failed: %v", err)
	}

	if len(doc.Phases) != 3 ||
		doc.Phases[0].Phase != 0 || doc.Phases[1].Phase != 1 || doc.Phases[2].Phase != 3 {
		t.Errorf("phases = %+v, want [0 1 3]", doc.Phases)
	}
	if got := laneNames(doc.Phases[0].Jobs); !reflect.DeepEqual(got, []string{"pull-kubevirt-build", "pull-kubevirt-generate", "pull-kubevirt-release-only-phase"}) {
		t.Errorf("phase 0 lanes = %v", got)
	}
	if got := laneNames(doc.Phases[1].Jobs); !reflect.DeepEqual(got, []string{"pull-kubevirt-e2e-k8s-1.37-sig-compute", "pull-kubevirt-e2e-k8s-1.38-sig-network"}) {
		t.Errorf("phase 1 lanes = %v", got)
	}
	if got := laneNames(doc.Phases[2].Jobs); !reflect.DeepEqual(got, []string{"pull-kubevirt-e2e-explicit-context"}) {
		t.Errorf("phase 3 lanes = %v", got)
	}

	wantInvalid := []phased.InvalidPhaseAnnotation{
		{Job: "pull-kubevirt-broken-phase", Annotation: "not-a-number"},
	}
	if !reflect.DeepEqual(doc.Invalid, wantInvalid) {
		t.Errorf("invalid annotations = %v, want %v", doc.Invalid, wantInvalid)
	}
	if got := laneNames(doc.InvalidJobs); !reflect.DeepEqual(got, []string{"pull-kubevirt-broken-phase"}) {
		t.Errorf("invalid jobs = %v, want [pull-kubevirt-broken-phase]", got)
	}

	// Only pull-kubevirt-manual-required matches the plugin's manual-required
	// filter and runs against main: the release-only job is excluded by its
	// branch matcher, and the optional, always_run and run_if_changed jobs
	// fail the predicate.
	if got := laneNames(doc.ManualRequired); !reflect.DeepEqual(got, []string{"pull-kubevirt-manual-required"}) {
		t.Errorf("manual required lanes = %v, want [pull-kubevirt-manual-required]", got)
	}

	// The remaining unannotated jobs split by trigger: the always_run and
	// run_if_changed jobs are automatic, the optional one is manual-only.
	if got := laneNames(doc.Automatic); !reflect.DeepEqual(got, []string{"pull-kubevirt-always-run-unannotated", "pull-kubevirt-run-if-changed", "pull-kubevirt-skip-if-only-changed"}) {
		t.Errorf("automatic lanes = %v", got)
	}
	if got := laneNames(doc.ManualOnly); !reflect.DeepEqual(got, []string{"pull-kubevirt-optional-manual"}) {
		t.Errorf("manual-only lanes = %v", got)
	}
}

func TestIsAutomatic(t *testing.T) {
	tests := []struct {
		name string
		job  config.Presubmit
		want bool
	}{
		{
			name: "always run",
			job:  config.Presubmit{AlwaysRun: true},
			want: true,
		},
		{
			name: "run if changed",
			job: config.Presubmit{RegexpChangeMatcher: config.RegexpChangeMatcher{
				RunIfChanged: "pkg/.*",
			}},
			want: true,
		},
		{
			name: "skip if only changed",
			job: config.Presubmit{RegexpChangeMatcher: config.RegexpChangeMatcher{
				SkipIfOnlyChanged: "docs/.*",
			}},
			want: true,
		},
		{
			name: "required manual job",
			job:  config.Presubmit{},
			want: false,
		},
		{
			name: "optional manual job",
			job:  config.Presubmit{Optional: true},
			want: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isAutomatic(tc.job); got != tc.want {
				t.Errorf("isAutomatic() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestLoadLaneDocReportsDistinctErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		repo    string
		wantErr string
	}{
		{
			name:    "missing file",
			input:   "testdata/does-not-exist.yaml",
			repo:    "kubevirt/kubevirt",
			wantErr: "reading job config",
		},
		{
			name:    "malformed yaml",
			input:   "testdata/presubmits-broken.yaml",
			repo:    "kubevirt/kubevirt",
			wantErr: "reading job config",
		},
		{
			name:    "unknown repo",
			input:   "testdata/presubmits-basic.yaml",
			repo:    "kubevirt/other",
			wantErr: "no presubmits found",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadLaneDoc(tc.input, tc.repo)
			if err == nil {
				t.Fatalf("loadLaneDoc() succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}
