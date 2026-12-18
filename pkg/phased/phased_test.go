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

package phased

import (
	"reflect"
	"testing"

	"sigs.k8s.io/prow/pkg/config"
)

func namedPresubmit(name string) config.Presubmit {
	return config.Presubmit{JobBase: config.JobBase{Name: name}}
}

func withPhaseAnnotation(ps config.Presubmit, value string) config.Presubmit {
	ps.Annotations = map[string]string{PhaseAnnotationKey: value}
	return ps
}

func withMutation(ps config.Presubmit, mutate func(*config.Presubmit)) config.Presubmit {
	mutate(&ps)
	return ps
}

func jobNames(jobs []config.Presubmit) []string {
	names := make([]string, 0, len(jobs))
	for _, job := range jobs {
		names = append(names, job.Name)
	}
	return names
}

func TestGroupJobsByPhaseSortsPhasesAscendingAndKeepsJobOrder(t *testing.T) {
	presubmits := []config.Presubmit{
		withPhaseAnnotation(namedPresubmit("phase-one-b"), "1"),
		withPhaseAnnotation(namedPresubmit("phase-zero-a"), "0"),
		withPhaseAnnotation(namedPresubmit("phase-ten-a"), "10"),
		withPhaseAnnotation(namedPresubmit("phase-one-a"), "1"),
		namedPresubmit("unannotated"),
	}

	phaseJobs, sortedPhases, invalid := GroupJobsByPhase(presubmits)

	wantSorted := []int{0, 1, 10}
	if !reflect.DeepEqual(sortedPhases, wantSorted) {
		t.Errorf("sortedPhases = %v, want %v", sortedPhases, wantSorted)
	}
	for phase, wantNames := range map[int][]string{
		0:  {"phase-zero-a"},
		1:  {"phase-one-b", "phase-one-a"},
		10: {"phase-ten-a"},
	} {
		if got := jobNames(phaseJobs[phase]); !reflect.DeepEqual(got, wantNames) {
			t.Errorf("phase %d jobs = %v, want %v", phase, got, wantNames)
		}
	}
	if len(invalid) != 0 {
		t.Errorf("invalid = %v, want none", invalid)
	}
}

func TestGroupJobsByPhaseReportsInvalidAnnotations(t *testing.T) {
	presubmits := []config.Presubmit{
		withPhaseAnnotation(namedPresubmit("invalid-phase"), "notanumber"),
		withPhaseAnnotation(namedPresubmit("empty-phase"), ""),
		withPhaseAnnotation(namedPresubmit("valid-phase"), "2"),
	}

	phaseJobs, sortedPhases, invalid := GroupJobsByPhase(presubmits)

	wantInvalid := []InvalidPhaseAnnotation{
		{Job: "invalid-phase", Annotation: "notanumber"},
		{Job: "empty-phase", Annotation: ""},
	}
	if !reflect.DeepEqual(invalid, wantInvalid) {
		t.Errorf("invalid = %v, want %v", invalid, wantInvalid)
	}
	if !reflect.DeepEqual(sortedPhases, []int{2}) {
		t.Errorf("sortedPhases = %v, want [2]", sortedPhases)
	}
	if got := jobNames(phaseJobs[2]); !reflect.DeepEqual(got, []string{"valid-phase"}) {
		t.Errorf("phase 2 jobs = %v, want [valid-phase]", got)
	}
}

func TestGroupJobsByPhaseAcceptsNegativePhases(t *testing.T) {
	presubmits := []config.Presubmit{
		withPhaseAnnotation(namedPresubmit("negative"), "-1"),
		withPhaseAnnotation(namedPresubmit("zero"), "0"),
	}

	phaseJobs, sortedPhases, invalid := GroupJobsByPhase(presubmits)

	if !reflect.DeepEqual(sortedPhases, []int{-1, 0}) {
		t.Errorf("sortedPhases = %v, want [-1 0]", sortedPhases)
	}
	if got := jobNames(phaseJobs[-1]); !reflect.DeepEqual(got, []string{"negative"}) {
		t.Errorf("phase -1 jobs = %v, want [negative]", got)
	}
	if len(invalid) != 0 {
		t.Errorf("invalid = %v, want none", invalid)
	}
}

func TestGroupJobsByPhaseWithoutAnnotationsReturnsEmptyResult(t *testing.T) {
	phaseJobs, sortedPhases, invalid := GroupJobsByPhase([]config.Presubmit{
		namedPresubmit("a"),
		namedPresubmit("b"),
	})

	if len(phaseJobs) != 0 || len(sortedPhases) != 0 || len(invalid) != 0 {
		t.Errorf("expected empty result, got phases %v, sorted %v, invalid %v", phaseJobs, sortedPhases, invalid)
	}
}

func TestIsManualRequired(t *testing.T) {
	tests := []struct {
		name string
		job  config.Presubmit
		want bool
	}{
		{
			name: "unannotated required manual job",
			job:  namedPresubmit("manual-job"),
			want: true,
		},
		{
			name: "valid phase annotation excludes the job",
			job:  withPhaseAnnotation(namedPresubmit("phased-job"), "1"),
			want: false,
		},
		{
			name: "invalid phase annotation excludes the job",
			job:  withPhaseAnnotation(namedPresubmit("invalid-annotated"), "notanumber"),
			want: false,
		},
		{
			name: "empty phase annotation excludes the job",
			job:  withPhaseAnnotation(namedPresubmit("empty-annotated"), ""),
			want: false,
		},
		{
			name: "optional job is not manual required",
			job: withMutation(namedPresubmit("optional-job"), func(ps *config.Presubmit) {
				ps.Optional = true
			}),
			want: false,
		},
		{
			name: "always run job is not manual required",
			job: withMutation(namedPresubmit("always-run-job"), func(ps *config.Presubmit) {
				ps.AlwaysRun = true
			}),
			want: false,
		},
		{
			name: "job with run_if_changed is not manual required",
			job: withMutation(namedPresubmit("run-if-changed-job"), func(ps *config.Presubmit) {
				ps.RegexpChangeMatcher.RunIfChanged = "pkg/.*"
			}),
			want: false,
		},
		{
			name: "job with skip_if_only_changed is not manual required",
			job: withMutation(namedPresubmit("skip-if-only-changed-job"), func(ps *config.Presubmit) {
				ps.RegexpChangeMatcher.SkipIfOnlyChanged = "docs/.*"
			}),
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsManualRequired(tc.job); got != tc.want {
				t.Errorf("IsManualRequired() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestJobContextPrefersExplicitContext(t *testing.T) {
	named := namedPresubmit("pull-kubevirt-build")
	if got := JobContext(named); got != "pull-kubevirt-build" {
		t.Errorf("JobContext() = %q, want %q", got, "pull-kubevirt-build")
	}

	withContext := namedPresubmit("pull-kubevirt-build")
	withContext.Context = "custom-context"
	if got := JobContext(withContext); got != "custom-context" {
		t.Errorf("JobContext() = %q, want %q", got, "custom-context")
	}
}
