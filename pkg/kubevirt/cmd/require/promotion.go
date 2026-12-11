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
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/prow/pkg/config"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/check"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
	"kubevirt.io/project-infra/pkg/querier"
)

const phaseAnnotation = "phased.kubevirt.io/phase"

func reconcilePresubmits(jobConfig *config.JobConfig, release *querier.SemVer, stage string) (bool, error) {
	if stage != "" && stage != "trial" && stage != "required" {
		return false, fmt.Errorf("unknown rollout stage %q: choose trial or required", stage)
	}
	targets, err := promotionTargets(jobConfig, release)
	if err != nil {
		return false, err
	}
	jobs := jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig]
	requiredCount := 0
	for _, index := range targets {
		if !jobs[index].Optional {
			requiredCount++
		}
	}
	if requiredCount != 0 && requiredCount != len(targets) {
		return false, fmt.Errorf("target cohort for %s mixes optional and required lanes; reconcile the cohort before promotion", release)
	}
	fullyRequired := requiredCount == len(targets)
	if stage == "" || (stage == "trial" && fullyRequired) {
		if !fullyRequired {
			return false, fmt.Errorf("target cohort for %s needs an explicit --stage=trial or --stage=required", release)
		}
		for _, index := range targets {
			job := jobs[index]
			if !job.ContextRequired() || (!job.AlwaysRun && !job.RunBeforeMerge) {
				return false, fmt.Errorf("job %s lacks required reporting or batch coverage", job.Name)
			}
		}
		return false, check.ValidatePresubmits(jobConfig)
	}
	if stage == "required" && !fullyRequired {
		for sig, index := range targets {
			if sig == "sig-network" {
				continue
			}
			job := jobs[index]
			if job.Annotations[phaseAnnotation] == "" || job.AlwaysRun || job.SkipReport {
				return false, fmt.Errorf("job %s has not entered a reporting trial; activate --stage=trial before requiring it", job.Name)
			}
		}
	}

	candidate := *jobConfig
	candidate.PresubmitsStatic = make(map[string][]config.Presubmit, len(jobConfig.PresubmitsStatic))
	for repo, presubmits := range jobConfig.PresubmitsStatic {
		candidate.PresubmitsStatic[repo] = presubmits
	}
	candidateJobs := make([]config.Presubmit, len(jobs))
	for index := range jobs {
		candidateJobs[index] = *jobs[index].DeepCopy()
	}
	candidate.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] = candidateJobs
	for sig, index := range targets {
		applyPromotionStage(&candidateJobs[index], sig, stage)
	}
	if stage == "required" {
		previous := querier.SemVer{Major: release.Major, Minor: strconv.Itoa(release.MinorInt() - 1)}
		setPresubmitsToRunBeforeMergeOnly(&candidate, &previous)
	}
	if err := check.ValidatePresubmits(&candidate); err != nil {
		return false, fmt.Errorf("promotion would produce invalid configuration: %w", err)
	}
	if reflect.DeepEqual(jobs, candidateJobs) {
		return false, nil
	}
	jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] = candidateJobs
	return true, nil
}

func promotionTargets(jobConfig *config.JobConfig, release *querier.SemVer) (map[string]int, error) {
	wanted := make(map[string]string, len(prowjobconfigs.PresubmitSigNames))
	for _, sig := range prowjobconfigs.PresubmitSigNames {
		wanted[prowjobconfigs.CreatePresubmitJobName(release, sig)] = sig
	}
	targets := make(map[string]int, len(wanted))
	for index, job := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		sig, managed := wanted[job.Name]
		if !managed {
			continue
		}
		if _, duplicate := targets[sig]; duplicate {
			return nil, fmt.Errorf("duplicate target job %s", job.Name)
		}
		if job.Spec == nil || len(job.Spec.Containers) == 0 ||
			prowjobconfigs.GetEnvValue(job, "TARGET") != prowjobconfigs.CreatePresubmitTargetValue(release, sig) {
			return nil, fmt.Errorf("job %s has missing or incorrect TARGET configuration", job.Name)
		}
		if job.RunIfChanged != "" || job.SkipIfOnlyChanged != "" {
			return nil, fmt.Errorf("job %s is path-conditional and cannot join the managed cohort", job.Name)
		}
		if err := validatePromotionBranches(job); err != nil {
			return nil, err
		}
		if value, annotated := job.Annotations[phaseAnnotation]; annotated {
			phase, err := strconv.Atoi(value)
			if err != nil || phase <= 0 {
				return nil, fmt.Errorf("job %s has invalid e2e phase %q", job.Name, value)
			}
		}
		targets[sig] = index
	}
	for _, sig := range prowjobconfigs.PresubmitSigNames {
		if _, exists := targets[sig]; !exists {
			return nil, fmt.Errorf("missing target job %s", prowjobconfigs.CreatePresubmitJobName(release, sig))
		}
	}
	return targets, nil
}

func validatePromotionBranches(job config.Presubmit) error {
	allowed := len(job.Branches) == 0
	for _, pattern := range job.Branches {
		matched, err := regexp.MatchString(pattern, "main")
		if err != nil {
			return fmt.Errorf("job %s has invalid branch pattern: %w", job.Name, err)
		}
		allowed = allowed || matched
	}
	for _, pattern := range job.SkipBranches {
		matched, err := regexp.MatchString(pattern, "main")
		if err != nil {
			return fmt.Errorf("job %s has invalid skipped branch pattern: %w", job.Name, err)
		}
		if matched {
			allowed = false
		}
	}
	if !allowed {
		return fmt.Errorf("job %s does not run on main", job.Name)
	}
	return nil
}

func applyPromotionStage(job *config.Presubmit, sig, stage string) {
	job.AlwaysRun = false
	job.SkipReport = false
	job.Optional = stage == "trial"
	job.RunBeforeMerge = stage == "required"
	if sig == "sig-network" {
		delete(job.Annotations, phaseAnnotation)
		setNetworkSmokeEnv(job, true)
		return
	}
	if job.Annotations == nil {
		job.Annotations = map[string]string{}
	}
	if _, annotated := job.Annotations[phaseAnnotation]; !annotated {
		job.Annotations[phaseAnnotation] = "1"
	}
}

func setNetworkSmokeEnv(job *config.Presubmit, enabled bool) {
	if job.Spec == nil || len(job.Spec.Containers) == 0 {
		return
	}
	if enabled {
		found := false
		for index := range job.Spec.Containers[0].Env {
			env := &job.Spec.Containers[0].Env[index]
			if env.Name == "SKIP_SMOKE" {
				env.Value, env.ValueFrom = "true", nil
				found = true
			}
		}
		if !found {
			job.Spec.Containers[0].Env = append(job.Spec.Containers[0].Env, corev1.EnvVar{Name: "SKIP_SMOKE", Value: "true"})
		}
		return
	}
	for index := range job.Spec.Containers {
		job.Spec.Containers[index].Env = slices.DeleteFunc(job.Spec.Containers[index].Env, func(env corev1.EnvVar) bool {
			return env.Name == "SKIP_SMOKE"
		})
	}
}
