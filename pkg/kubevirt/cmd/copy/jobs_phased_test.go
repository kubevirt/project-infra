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

package copy

import (
	"strings"
	"testing"

	"github.com/go-test/deep"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/prow/pkg/config"

	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
)

func TestCopiedPresubmitsRemainStagedUntilExplicitActivation(t *testing.T) {
	sourceRelease := newMinorSemver("1", "37")
	targetRelease := newMinorSemver("1", "38")
	var jobs []config.Presubmit
	want := map[string]config.Presubmit{}
	for _, lane := range []struct {
		sig    string
		phase  string
		target string
	}{
		{sig: "sig-compute", phase: "1", target: "k8s-1.38-sig-compute-parallel"},
		{sig: "sig-compute-serial", phase: "1", target: "k8s-1.38-sig-compute-serial"},
		{sig: "sig-network", target: "k8s-1.38-sig-network"},
		{sig: "sig-network-smoke", phase: "1", target: "k8s-1.38-sig-network-smoke"},
		{sig: "sig-operator", phase: "1", target: "k8s-1.38-sig-operator"},
		{sig: "sig-storage", phase: "3", target: "k8s-1.38-sig-storage"},
	} {
		source := config.Presubmit{
			Optional:       false,
			RunBeforeMerge: true,
			JobBase: config.JobBase{
				Name: "pull-kubevirt-e2e-k8s-1.37-" + lane.sig,
				Annotations: map[string]string{
					"fork-per-release":    "true",
					"testgrid-dashboards": "kubevirt-presubmits",
				},
				Spec: &corev1.PodSpec{Containers: []corev1.Container{{
					Env: []corev1.EnvVar{
						{Name: "UNRELATED", Value: "preserve"},
						{Name: "TARGET", Value: strings.Replace(lane.target, "1.38", "1.37", 1)},
					},
				}}},
				Labels: map[string]string{"preset-shared-images": "true"},
			},
		}
		if lane.phase != "" {
			source.Annotations["phased.kubevirt.io/phase"] = lane.phase
		}
		jobs = append(jobs, source)
		want[source.Name] = *source.DeepCopy()

		target := source.DeepCopy()
		target.Name = "pull-kubevirt-e2e-k8s-1.38-" + lane.sig
		target.Optional = true
		target.RunBeforeMerge = false
		delete(target.Annotations, "phased.kubevirt.io/phase")
		target.Spec.Containers[0].Env[1].Value = lane.target
		want[target.Name] = *target
	}
	special := createPresubmitJobForRelease(sourceRelease, "sig-compute-migrations", false, false, false, config.Brancher{})
	special.Annotations["phased.kubevirt.io/phase"] = "1"
	jobs = append(jobs, special)
	want[special.Name] = *special.DeepCopy()
	jobConfig := config.JobConfig{
		PresubmitsStatic: map[string][]config.Presubmit{
			prowjobconfigs.OrgAndRepoForJobConfig: jobs,
		},
	}

	if updated := copyPresubmitJobsForNewProvider(&jobConfig, targetRelease, sourceRelease); !updated {
		t.Error("no staged lanes were copied")
	}
	got := map[string]config.Presubmit{}
	for _, job := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		if _, duplicate := got[job.Name]; duplicate {
			t.Errorf("duplicate copied job %q", job.Name)
		}
		got[job.Name] = job
	}
	if diff := deep.Equal(got, want); len(diff) != 0 {
		t.Errorf("copied lanes must be optional, unannotated, and preserve unrelated configuration: %v", diff)
	}
	beforeRepeat := make([]config.Presubmit, len(jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig]))
	for index := range beforeRepeat {
		beforeRepeat[index] = *jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][index].DeepCopy()
	}
	if updated := copyPresubmitJobsForNewProvider(&jobConfig, targetRelease, sourceRelease); updated {
		t.Error("copying the same provider again changed the configuration")
	}
	if diff := deep.Equal(jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig], beforeRepeat); len(diff) != 0 {
		t.Errorf("copying the same provider again modified existing lanes: %v", diff)
	}
}
