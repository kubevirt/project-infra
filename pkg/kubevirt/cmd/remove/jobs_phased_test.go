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

package remove

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-test/deep"
	"github.com/spf13/cobra"
	"sigs.k8s.io/prow/pkg/config"
	"sigs.k8s.io/yaml"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
)

func TestRetirementAcceptsRequiredPhasedAndReviewGatedReplacements(t *testing.T) {
	jobs := requiredPhasedReplacements()
	jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
		prowjobconfigs.OrgAndRepoForJobConfig: jobs,
	}}

	retirement, retirementMessage := ensureSigJobsAreRequired(jobConfig, newMinorSemver("1", "37"))
	deactivation, deactivationMessage := ensureSigJobsDoAlwaysRun(jobConfig, newMinorSemver("1", "37"))

	if retirement != ALL_JOBS_ARE_REQUIRED {
		t.Errorf("required phased coverage rejected for job retirement: %s", retirementMessage)
	}
	if deactivation != ALL_JOBS_DO_ALWAYS_RUN {
		t.Errorf("required phased coverage rejected for lane deactivation: %s", deactivationMessage)
	}
}

func TestRetirementRejectsEachMissingReplacementLane(t *testing.T) {
	for _, missing := range []string{"sig-compute", "sig-compute-serial", "sig-network", "sig-network-smoke", "sig-operator", "sig-storage"} {
		t.Run(missing, func(t *testing.T) {
			jobs := requiredPhasedReplacements()
			baseline := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
				prowjobconfigs.OrgAndRepoForJobConfig: jobs,
			}}
			assertReplacementCoverageAccepted(t, baseline)
			missingName := "pull-kubevirt-e2e-k8s-1.37-" + missing
			jobs = slices.DeleteFunc(jobs, func(job config.Presubmit) bool { return job.Name == missingName })
			jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
				prowjobconfigs.OrgAndRepoForJobConfig: jobs,
			}}

			retirement, message := ensureSigJobsAreRequired(jobConfig, newMinorSemver("1", "37"))
			deactivation, _ := ensureSigJobsDoAlwaysRun(jobConfig, newMinorSemver("1", "37"))

			if retirement != NOT_ALL_JOBS_EXIST {
				t.Errorf("missing %s was not reported as missing coverage: %s", missingName, message)
			}
			if deactivation != NOT_ALL_ALWAYS_RUN_JOBS_EXIST {
				t.Errorf("missing %s did not prevent deactivation", missingName)
			}
		})
	}
}

func TestRetirementRejectsUnsafeReplacementSettings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*config.Presubmit)
	}{
		{name: "optional trial", change: func(job *config.Presubmit) { job.Optional = true }},
		{name: "nonreporting job", change: func(job *config.Presubmit) { job.SkipReport = true }},
		{name: "missing batch selection", change: func(job *config.Presubmit) { job.RunBeforeMerge = false }},
		{name: "invalid annotation", change: func(job *config.Presubmit) { job.Annotations["phased.kubevirt.io/phase"] = "invalid" }},
		{name: "later phase starts immediately", change: func(job *config.Presubmit) { job.AlwaysRun = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
				prowjobconfigs.OrgAndRepoForJobConfig: requiredPhasedReplacements(),
			}}
			assertReplacementCoverageAccepted(t, jobConfig)
			tc.change(&jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][0])

			retirement, message := ensureSigJobsAreRequired(jobConfig, newMinorSemver("1", "37"))
			deactivation, _ := ensureSigJobsDoAlwaysRun(jobConfig, newMinorSemver("1", "37"))

			if retirement != NOT_ALL_JOBS_ARE_REQUIRED {
				t.Errorf("unsafe replacement did not block retirement: %s", message)
			}
			if deactivation != NOT_ALL_JOBS_DO_ALWAYS_RUN {
				t.Error("unsafe replacement did not block deactivation")
			}
		})
	}
}

func TestRetiringPresubmitsRemovesAllAutomaticExecutionPaths(t *testing.T) {
	release := newMinorSemver("1", "34")
	var jobs, want []config.Presubmit
	for _, sig := range []string{"sig-compute", "sig-compute-serial", "sig-network", "sig-network-smoke", "sig-operator", "sig-storage"} {
		job := config.Presubmit{
			JobBase: config.JobBase{
				Name: "pull-kubevirt-e2e-k8s-1.34-" + sig,
				Annotations: map[string]string{
					"phased.kubevirt.io/phase": "1",
					"testgrid-dashboards":      "kubevirt-presubmits",
				},
			},
			Optional:       false,
			RunBeforeMerge: true,
		}
		jobs = append(jobs, job)
		expected := job.DeepCopy()
		delete(expected.Annotations, "phased.kubevirt.io/phase")
		expected.Optional = true
		expected.RunBeforeMerge = false
		want = append(want, *expected)
	}
	current := requiredPhasedReplacements()[0]
	jobs = append(jobs, current)
	want = append(want, *current.DeepCopy())
	jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
		prowjobconfigs.OrgAndRepoForJobConfig: jobs,
	}}

	updated := updatePresubmitsAlwaysRunField(&jobConfig, release)

	if !updated {
		t.Error("removing retired phase membership must count as a configuration change")
	}
	if diff := deep.Equal(jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig], want); len(diff) != 0 {
		t.Errorf("retired lanes must be optional and unannotated while current coverage stays unchanged: %v", diff)
	}
	if updated := updatePresubmitsAlwaysRunField(&jobConfig, release); updated {
		t.Error("retiring the same lanes again changed the configuration")
	}

	if updated := deleteSigPresubmitJobsForRelease(&jobConfig, release); !updated {
		t.Error("retired managed lanes were not deleted")
	}
	if diff := deep.Equal(jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig], []config.Presubmit{current}); len(diff) != 0 {
		t.Errorf("deletion must remove serial and smoke lanes but preserve current coverage: %v", diff)
	}
}

func TestRetirementRejectsDuplicateReplacementJobs(t *testing.T) {
	jobs := requiredPhasedReplacements()
	jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
		prowjobconfigs.OrgAndRepoForJobConfig: jobs,
	}}
	assertReplacementCoverageAccepted(t, jobConfig)
	jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] = append(jobs, *jobs[0].DeepCopy())

	result, message := ensureSigJobsAreRequired(jobConfig, newMinorSemver("1", "37"))

	if result != NOT_ALL_JOBS_ARE_REQUIRED {
		t.Errorf("ambiguous replacement coverage was accepted: %s", message)
	}
}

func TestDeactivationCommandAcceptsPhasedReplacementsBeforeRetiringTheFourthVersion(t *testing.T) {
	jobs := requiredPhasedReplacements()
	retired := *jobs[0].DeepCopy()
	retired.Name = "pull-kubevirt-e2e-k8s-1.34-sig-compute"
	jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
		prowjobconfigs.OrgAndRepoForJobConfig: append(jobs, retired),
	}}
	content, err := yaml.Marshal(&jobConfig)
	if err != nil {
		t.Fatal(err)
	}
	content = append([]byte("# preserve retirement provenance\n"), content...)
	path := filepath.Join(t.TempDir(), "presubmits.yaml")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repos/kubernetes/kubernetes/releases" {
			t.Errorf("unexpected release request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `[
			{"tag_name":"v1.37.0","published_at":"2026-08-01T00:00:00Z"},
			{"tag_name":"v1.36.0","published_at":"2026-04-01T00:00:00Z"},
			{"tag_name":"v1.35.0","published_at":"2025-12-01T00:00:00Z"},
			{"tag_name":"v1.34.0","published_at":"2025-08-01T00:00:00Z"}
		]`); err != nil {
			t.Errorf("writing release response: %v", err)
		}
	}))
	defer server.Close()
	previousFlags, previousOptions := flags.Options, removeAlwaysRunOpts
	t.Cleanup(func() { flags.Options, removeAlwaysRunOpts = previousFlags, previousOptions })
	flags.Options = flags.GlobalOptions{GitHubEndPoint: server.URL + "/"}
	removeAlwaysRunOpts = removeAlwaysRunOptions{jobConfigPathKubevirtPresubmits: path}

	if err := runAlwaysRunCommand(&cobra.Command{}, nil); err != nil {
		t.Fatal(err)
	}

	result, err := config.ReadJobConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	expectedRetired := retired.DeepCopy()
	expectedRetired.Annotations = nil
	expectedRetired.Optional = true
	expectedRetired.RunBeforeMerge = false
	want := append(jobs, *expectedRetired)
	for index := range want {
		want[index].SourcePath = path // Added by the Prow configuration loader.
	}
	if diff := deep.Equal(result.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig], want); len(diff) != 0 {
		t.Errorf("the command must retain required latest coverage and deactivate only the fourth minor: %v", diff)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "# preserve retirement provenance") {
		t.Error("deactivation discarded an unrelated YAML comment")
	}
}

func TestWritingJobConfigurationPreservesUnrelatedComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presubmits.yaml")
	source := []byte("# retain this provenance\npresubmits:\n  kubevirt/kubevirt:\n  - name: retained\n    always_run: false # defer execution\n")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	jobConfig, err := config.ReadJobConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][0].Optional = true
	previousFlags := flags.Options
	t.Cleanup(func() { flags.Options = previousFlags })
	flags.Options = flags.GlobalOptions{}

	if err := writeJobConfig(&jobConfig, path); err != nil {
		t.Fatal(err)
	}

	result, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"# retain this provenance", "always_run: false # defer execution", "optional: true"} {
		if !strings.Contains(string(result), text) {
			t.Errorf("written configuration lost %q:\n%s", text, result)
		}
	}
}

func requiredPhasedReplacements() []config.Presubmit {
	var jobs []config.Presubmit
	for _, sig := range []string{"sig-compute", "sig-compute-serial", "sig-network", "sig-network-smoke", "sig-operator", "sig-storage"} {
		job := config.Presubmit{
			JobBase:        config.JobBase{Name: "pull-kubevirt-e2e-k8s-1.37-" + sig},
			Optional:       false,
			RunBeforeMerge: true,
			Reporter:       config.Reporter{SkipReport: false},
		}
		if sig != "sig-network" {
			job.Annotations = map[string]string{"phased.kubevirt.io/phase": "1"}
		}
		jobs = append(jobs, job)
	}
	return jobs
}

func assertReplacementCoverageAccepted(t *testing.T, jobConfig config.JobConfig) {
	t.Helper()
	retirement, message := ensureSigJobsAreRequired(jobConfig, newMinorSemver("1", "37"))
	if retirement != ALL_JOBS_ARE_REQUIRED {
		t.Fatalf("eligible baseline must permit retirement before exercising the rejection: %s", message)
	}
	deactivation, message := ensureSigJobsDoAlwaysRun(jobConfig, newMinorSemver("1", "37"))
	if deactivation != ALL_JOBS_DO_ALWAYS_RUN {
		t.Fatalf("eligible baseline must permit deactivation before exercising the rejection: %s", message)
	}
}
