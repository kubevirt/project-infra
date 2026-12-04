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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-test/deep"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/prow/pkg/config"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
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

func TestCopyCommandPreservesOriginalCommentsAndStagesTheNewProvider(t *testing.T) {
	directory := t.TempDir()
	presubmitsPath, periodicsPath := filepath.Join(directory, "presubmits.yaml"), filepath.Join(directory, "periodics.yaml")
	presubmits := `# preserve original presubmit comments
presubmits:
  kubevirt/kubevirt:
  - name: pull-kubevirt-e2e-k8s-1.37-sig-storage
    annotations:
      phased.kubevirt.io/phase: "1"
    always_run: false
    spec:
      containers:
      - image: example.invalid/runner # preserve source image explanation
        env:
        - name: TARGET
          value: k8s-1.37-sig-storage
`
	periodics := `# preserve original periodic comments
periodics:
- name: periodic-kubevirt-e2e-k8s-1.37-sig-storage
  cron: "0 1,7,13,19 * * *"
  spec:
    containers:
    - image: example.invalid/runner
      env:
      - name: TARGET
        value: k8s-1.37-sig-storage
`
	if err := os.WriteFile(presubmitsPath, []byte(presubmits), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(periodicsPath, []byte(periodics), 0600); err != nil {
		t.Fatal(err)
	}
	previousFlags, previousOptions := flags.Options, copyJobsOpts
	t.Cleanup(func() { flags.Options, copyJobsOpts = previousFlags, previousOptions })
	flags.Options = flags.GlobalOptions{GitHubEndPoint: "http://127.0.0.1:1/"}
	copyJobsOpts = copyJobOptions{
		jobConfigPathKubevirtPresubmits: presubmitsPath,
		jobConfigPathKubevirtPeriodics:  periodicsPath,
		k8sReleaseSemver:                "1.38",
	}

	if err := run(&cobra.Command{}, nil); err != nil {
		t.Fatal(err)
	}

	presubmitResult, err := os.ReadFile(presubmitsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(presubmitResult), "# preserve original presubmit comments") ||
		!strings.Contains(string(presubmitResult), "# preserve source image explanation") {
		t.Error("copying presubmits discarded original comments")
	}
	parsed, err := config.ReadJobConfig(presubmitsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig]) != 2 {
		t.Fatal("expected the original job and one staged copy")
	}
	newJob := parsed.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][1]
	if newJob.Name != "pull-kubevirt-e2e-k8s-1.38-sig-storage" || !newJob.Optional ||
		newJob.AlwaysRun || newJob.RunBeforeMerge || newJob.Annotations["phased.kubevirt.io/phase"] != "" {
		t.Errorf("copied provider was not left staged: %+v", newJob)
	}
	periodicResult, err := os.ReadFile(periodicsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(periodicResult), "# preserve original periodic comments") ||
		!strings.Contains(string(periodicResult), "periodic-kubevirt-e2e-k8s-1.38-sig-storage") {
		t.Error("copying periodics lost provenance or failed to add the new provider")
	}
}
