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

package require

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-test/deep"
	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/prow/pkg/config"
	"sigs.k8s.io/yaml"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
)

func TestExplicitTrialActivatesOptionalPhasesWithoutDemotingRequiredCoverage(t *testing.T) {
	jobConfig := withStaged138AndRequired137()
	requiredBefore := executionForVersion(jobConfig, "1.37")
	phaseOneTrial := executionSettings{Optional: true, Phase: "1"}
	want := map[string]executionSettings{
		"sig-compute": phaseOneTrial, "sig-compute-serial": phaseOneTrial,
		"sig-network": {Optional: true}, "sig-network-smoke": phaseOneTrial,
		"sig-operator": phaseOneTrial, "sig-storage": phaseOneTrial,
	}

	updated, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "trial")

	if err != nil || !updated {
		t.Fatalf("explicit trial was not activated: updated=%v, error=%v", updated, err)
	}
	if diff := deep.Equal(executionForVersion(jobConfig, "1.38"), want); len(diff) != 0 {
		t.Errorf("trial execution settings differ: %v", diff)
	}
	if diff := deep.Equal(executionForVersion(jobConfig, "1.37"), requiredBefore); len(diff) != 0 {
		t.Errorf("a trial demoted existing required coverage: %v", diff)
	}
	updated, err = reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "trial")
	if err != nil || updated {
		t.Errorf("repeating the trial must be a no-op: updated=%v, error=%v", updated, err)
	}
}

func TestExplicitRequiredStageRotatesSmokeAndPreservesBatchCoverage(t *testing.T) {
	jobConfig := withStaged138AndRequired137()
	if _, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "trial"); err != nil {
		t.Fatal(err)
	}
	phaseOneRequired := executionSettings{RunBeforeMerge: true, Phase: "1"}
	want := map[string]executionSettings{
		"sig-compute": phaseOneRequired, "sig-compute-serial": phaseOneRequired,
		"sig-network": {RunBeforeMerge: true}, "sig-network-smoke": phaseOneRequired,
		"sig-operator": phaseOneRequired, "sig-storage": phaseOneRequired,
	}
	reviewGated := executionSettings{RunBeforeMerge: true}
	wantPrevious := map[string]executionSettings{
		"sig-compute": reviewGated, "sig-compute-serial": reviewGated,
		"sig-network": reviewGated, "sig-network-smoke": {Optional: true},
		"sig-operator": reviewGated, "sig-storage": reviewGated,
	}

	updated, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "required")

	if err != nil || !updated {
		t.Fatalf("trial was not made required: updated=%v, error=%v", updated, err)
	}
	if diff := deep.Equal(executionForVersion(jobConfig, "1.38"), want); len(diff) != 0 {
		t.Errorf("required execution settings differ: %v", diff)
	}
	if diff := deep.Equal(executionForVersion(jobConfig, "1.37"), wantPrevious); len(diff) != 0 {
		t.Errorf("previous-version execution settings differ: %v", diff)
	}
	fullNetwork := map[string]string{}
	for _, job := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		if strings.HasSuffix(job.Name, "-sig-network") {
			fullNetwork[job.Name] = prowjobconfigs.GetEnvValue(job, "SKIP_SMOKE")
		}
	}
	if diff := deep.Equal(fullNetwork, map[string]string{
		"pull-kubevirt-e2e-k8s-1.37-sig-network": "",
		"pull-kubevirt-e2e-k8s-1.38-sig-network": "true",
	}); len(diff) != 0 {
		t.Errorf("network smoke ownership did not rotate coherently: %v", diff)
	}
	updated, err = reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "required")
	if err != nil || updated {
		t.Errorf("repeating required promotion must be a no-op: updated=%v, error=%v", updated, err)
	}
	before := promotionSnapshot(t, jobConfig)
	updated, err = reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "trial")
	if err != nil || updated || promotionSnapshot(t, jobConfig) != before {
		t.Errorf("requesting a trial must not downgrade required coverage: updated=%v, error=%v", updated, err)
	}
}

func TestPromotionPreflightRejectsUnsafeInputsWithoutPartialChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stage  string
		change func(*testing.T, *config.JobConfig)
	}{
		{name: "activation stage omitted"},
		{name: "required stage before trial", stage: "required"},
		{name: "unknown stage", stage: "unknown"},
		{name: "missing serial lane", stage: "trial", change: func(_ *testing.T, jc *config.JobConfig) {
			jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] = slices.DeleteFunc(
				jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig],
				func(job config.Presubmit) bool { return job.Name == "pull-kubevirt-e2e-k8s-1.38-sig-compute-serial" },
			)
		}},
		{name: "duplicate target lane", stage: "trial", change: func(t *testing.T, jc *config.JobConfig) {
			jobs := jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig]
			target := promotionLane(t, jc, "pull-kubevirt-e2e-k8s-1.38-sig-compute")
			jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] = append(jobs, *target.DeepCopy())
		}},
		{name: "mixed optional and required target cohort", stage: "trial", change: func(t *testing.T, jc *config.JobConfig) {
			promotionLane(t, jc, "pull-kubevirt-e2e-k8s-1.38-sig-compute").Optional = false
		}},
		{name: "path-conditional target", stage: "trial", change: func(t *testing.T, jc *config.JobConfig) {
			promotionLane(t, jc, "pull-kubevirt-e2e-k8s-1.38-sig-compute").RunIfChanged = "pkg/.*"
		}},
		{name: "invalid target phase", stage: "trial", change: func(t *testing.T, jc *config.JobConfig) {
			promotionLane(t, jc, "pull-kubevirt-e2e-k8s-1.38-sig-compute").Annotations = map[string]string{phaseAnnotation: "invalid"}
		}},
		{name: "existing phase-zero configuration invalid", stage: "trial", change: func(t *testing.T, jc *config.JobConfig) {
			promotionLane(t, jc, "build").SkipReport = true
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobConfig := withStaged138AndRequired137()
			if tc.change != nil {
				tc.change(t, &jobConfig)
			}
			before := promotionSnapshot(t, jobConfig)

			updated, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), tc.stage)

			if err == nil || updated {
				t.Errorf("unsafe promotion was accepted: updated=%v, error=%v", updated, err)
			}
			if promotionSnapshot(t, jobConfig) != before {
				t.Error("failed preflight partially modified configuration")
			}
		})
	}
}

func TestPromotionDoesNotDependOnJobOrdering(t *testing.T) {
	forward, reversed := withStaged138AndRequired137(), withStaged138AndRequired137()
	slices.Reverse(reversed.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig])
	for _, stage := range []string{"trial", "required"} {
		if _, err := reconcilePresubmits(&forward, newMinorSemver("1", "38"), stage); err != nil {
			t.Fatal(err)
		}
		if _, err := reconcilePresubmits(&reversed, newMinorSemver("1", "38"), stage); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"1.37", "1.38"} {
		if diff := deep.Equal(executionForVersion(forward, version), executionForVersion(reversed, version)); len(diff) != 0 {
			t.Errorf("job ordering changed promotion of %s: %v", version, diff)
		}
	}
}

func TestPromotionOptionsRejectUnknownStageAndInvalidMinorVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presubmits.yaml")
	if err := os.WriteFile(path, []byte("presubmits: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ stage, version string }{
		{stage: "unknown"}, {stage: "trial", version: "not-a-version"}, {version: "1.38.0"},
	} {
		options := requirePresubmitsOptions{jobConfigPathKubevirtPresubmits: path, stage: tc.stage, k8sReleaseSemver: tc.version}
		if err := options.Validate(); err == nil {
			t.Errorf("invalid promotion options accepted: %+v", tc)
		}
	}
	options := requirePresubmitsOptions{jobConfigPathKubevirtPresubmits: path, stage: "trial", k8sReleaseSemver: "1.38"}
	if err := options.Validate(); err != nil {
		t.Errorf("explicit trial options rejected: %v", err)
	}
}

func TestNetworkSmokeEnvironmentCanBeEnabledUpdatedAndRemoved(t *testing.T) {
	job := config.Presubmit{JobBase: config.JobBase{Spec: &corev1.PodSpec{
		Containers: []corev1.Container{{Env: []corev1.EnvVar{{Name: "TARGET", Value: "full-network"}}}},
	}}}
	setNetworkSmokeEnv(&job, true)
	if got := prowjobconfigs.GetEnvValue(job, "SKIP_SMOKE"); got != "true" {
		t.Errorf("SKIP_SMOKE = %q, want true", got)
	}
	job.Spec.Containers[0].Env[1].Value = "false"
	setNetworkSmokeEnv(&job, true)
	if len(job.Spec.Containers[0].Env) != 2 || prowjobconfigs.GetEnvValue(job, "SKIP_SMOKE") != "true" {
		t.Error("enabling an existing SKIP_SMOKE value must update, not duplicate it")
	}
	setNetworkSmokeEnv(&job, false)
	if diff := deep.Equal(job.Spec.Containers[0].Env, []corev1.EnvVar{{Name: "TARGET", Value: "full-network"}}); len(diff) != 0 {
		t.Errorf("removing SKIP_SMOKE changed unrelated environment: %v", diff)
	}
	withoutSpec := config.Presubmit{}
	setNetworkSmokeEnv(&withoutSpec, false)
	if withoutSpec.Spec != nil {
		t.Error("demoting a job without a pod spec must not invent one")
	}
}

func TestRequiredPromotionRejectsATrialThatStoppedReporting(t *testing.T) {
	jobConfig := withStaged138AndRequired137()
	if _, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "trial"); err != nil {
		t.Fatal(err)
	}
	promotionLane(t, &jobConfig, "pull-kubevirt-e2e-k8s-1.38-sig-compute").SkipReport = true
	before := promotionSnapshot(t, jobConfig)

	updated, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "38"), "required")

	if err == nil || updated || promotionSnapshot(t, jobConfig) != before {
		t.Errorf("a nonreporting trial must not be required or partially modified: updated=%v, error=%v", updated, err)
	}
}

func TestAuditingRequiredCoverageRejectsNonreportingOrUnscheduledFullNetwork(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*config.Presubmit)
	}{
		{name: "nonreporting full network", change: func(job *config.Presubmit) { job.SkipReport = true }},
		{name: "full network missing batch selection", change: func(job *config.Presubmit) { job.RunBeforeMerge = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobConfig := withStaged138AndRequired137()
			if _, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "37"), ""); err != nil {
				t.Fatalf("eligible required baseline rejected: %v", err)
			}
			tc.change(promotionLane(t, &jobConfig, "pull-kubevirt-e2e-k8s-1.37-sig-network"))
			before := promotionSnapshot(t, jobConfig)

			updated, err := reconcilePresubmits(&jobConfig, newMinorSemver("1", "37"), "")

			if err == nil || updated || promotionSnapshot(t, jobConfig) != before {
				t.Errorf("unsafe required coverage was accepted or modified: updated=%v, error=%v", updated, err)
			}
		})
	}
}

func TestExplicitVersionTrialCommandDoesNotRequireGitHubAccess(t *testing.T) {
	jobConfig := withStaged138AndRequired137()
	content, err := yaml.Marshal(&jobConfig)
	if err != nil {
		t.Fatal(err)
	}
	content = append([]byte("# preserve promotion provenance\n"), content...)
	path := filepath.Join(t.TempDir(), "presubmits.yaml")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	previousFlags, previousOptions := flags.Options, requirePresubmitsOpts
	t.Cleanup(func() { flags.Options, requirePresubmitsOpts = previousFlags, previousOptions })
	flags.Options = flags.GlobalOptions{GitHubEndPoint: "://must-not-create-a-client"}
	requirePresubmitsOpts = requirePresubmitsOptions{
		jobConfigPathKubevirtPresubmits: path, stage: "trial", k8sReleaseSemver: "1.38",
	}

	if err := run(&cobra.Command{}, nil); err != nil {
		t.Fatal(err)
	}

	result, err := config.ReadJobConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	compute := promotionLane(t, &result, "pull-kubevirt-e2e-k8s-1.38-sig-compute")
	if !compute.Optional || compute.AlwaysRun || compute.Annotations[phaseAnnotation] != "1" {
		t.Errorf("offline command did not activate the requested trial: %+v", compute)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "# preserve promotion provenance") {
		t.Error("promotion command discarded an unrelated YAML comment")
	}
}

func TestMonthlyRequirerSelectsRequiredStageAndRespectsHeldProposals(t *testing.T) {
	jobConfig, err := config.ReadJobConfig("../../../../github/ci/prow-deploy/files/jobs/kubevirt/project-infra/project-infra-periodics.yaml")
	if err != nil {
		t.Fatal(err)
	}
	command := ""
	for _, job := range jobConfig.Periodics {
		if job.Name != "periodic-kubevirt-presubmit-requirer" {
			continue
		}
		if job.Spec == nil || len(job.Spec.Containers) != 1 || len(job.Spec.Containers[0].Args) != 1 {
			t.Fatal("monthly requirer must have one generator command")
		}
		command = job.Spec.Containers[0].Args[0]
	}
	if command == "" {
		t.Fatal("monthly requirer definition is missing")
	}
	for purpose, invocation := range map[string]string{
		"explicit required stage":       "require presubmits --stage=required",
		"respect human holds":           "--missing-labels do-not-merge/hold",
		"retire only after promotion":   "&& go run ./robots/kubevirt remove always_run",
		"reuse the existing bot branch": "--branch require-kubevirt-presubmits",
	} {
		if !strings.Contains(command, invocation) {
			t.Errorf("monthly requirer does not %s: missing %q", purpose, invocation)
		}
	}
}

type executionSettings struct {
	AlwaysRun, Optional, RunBeforeMerge, SkipReport bool
	Phase                                           string
}

func executionForVersion(jc config.JobConfig, version string) map[string]executionSettings {
	result := map[string]executionSettings{}
	prefix := "pull-kubevirt-e2e-k8s-" + version + "-"
	for _, job := range jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		if strings.HasPrefix(job.Name, prefix) {
			result[strings.TrimPrefix(job.Name, prefix)] = executionSettings{
				AlwaysRun: job.AlwaysRun, Optional: job.Optional, RunBeforeMerge: job.RunBeforeMerge,
				SkipReport: job.SkipReport, Phase: job.Annotations["phased.kubevirt.io/phase"],
			}
		}
	}
	return result
}

func promotionSnapshot(t *testing.T, jc config.JobConfig) string {
	t.Helper()
	content, err := json.Marshal(jc)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func promotionLane(t *testing.T, jc *config.JobConfig, name string) *config.Presubmit {
	t.Helper()
	for index := range jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		job := &jc.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][index]
		if job.Name == name {
			return job
		}
	}
	t.Fatalf("fixture is missing lane %s", name)
	return nil
}

func withStaged138AndRequired137() config.JobConfig {
	jobs := []config.Presubmit{{
		JobBase:   config.JobBase{Name: "build", Annotations: map[string]string{"phased.kubevirt.io/phase": "0"}},
		AlwaysRun: true,
	}}
	for _, cohort := range []struct {
		version  string
		optional bool
		phase    string
	}{
		{version: "1.37", optional: false, phase: "1"},
		{version: "1.38", optional: true},
	} {
		for _, lane := range []struct{ sig, target string }{
			{sig: "sig-compute", target: "sig-compute-parallel"},
			{sig: "sig-compute-serial", target: "sig-compute-serial"},
			{sig: "sig-network", target: "sig-network"},
			{sig: "sig-network-smoke", target: "sig-network-smoke"},
			{sig: "sig-operator", target: "sig-operator"},
			{sig: "sig-storage", target: "sig-storage"},
		} {
			job := config.Presubmit{
				JobBase: config.JobBase{
					Name: "pull-kubevirt-e2e-k8s-" + cohort.version + "-" + lane.sig,
					Spec: &corev1.PodSpec{Containers: []corev1.Container{{
						Env: []corev1.EnvVar{{Name: "TARGET", Value: "k8s-" + cohort.version + "-" + lane.target}},
					}}},
				},
				Optional: cohort.optional, RunBeforeMerge: !cohort.optional,
			}
			if lane.sig != "sig-network" && cohort.phase != "" {
				job.Annotations = map[string]string{"phased.kubevirt.io/phase": cohort.phase}
			}
			if lane.sig == "sig-network" && cohort.version == "1.37" {
				job.Spec.Containers[0].Env = append(job.Spec.Containers[0].Env, corev1.EnvVar{Name: "SKIP_SMOKE", Value: "true"})
			}
			jobs = append(jobs, job)
		}
	}
	return config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{prowjobconfigs.OrgAndRepoForJobConfig: jobs}}
}
