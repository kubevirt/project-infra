/*
 * Copyright 2021 The KubeVirt Authors.
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *     http://www.apache.org/licenses/LICENSE-2.0
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 */

package require

import (
	"testing"

	"sigs.k8s.io/prow/pkg/config"

	"kubevirt.io/project-infra/pkg/querier"
)

func TestPromotionTargetsRequireTheCompleteCohortAndCorrectTargets(t *testing.T) {
	jobConfig := withStaged138AndRequired137()
	targets, err := promotionTargets(&jobConfig, newMinorSemver("1", "38"))
	if err != nil || len(targets) != 6 {
		t.Fatalf("complete staged cohort rejected: targets=%v, error=%v", targets, err)
	}
	job := promotionLane(t, &jobConfig, "pull-kubevirt-e2e-k8s-1.38-sig-compute-serial")
	job.Spec.Containers[0].Env[0].Value = "k8s-1.38-sig-compute-parallel"

	_, err = promotionTargets(&jobConfig, newMinorSemver("1", "38"))

	if err == nil {
		t.Error("a serial lane with a parallel TARGET was accepted")
	}
}

func TestPromotionBranchSelection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		brancher  config.Brancher
		wantError bool
	}{
		{name: "unrestricted job"},
		{name: "release branches excluded", brancher: config.Brancher{SkipBranches: []string{`release-\d+\.\d+`}}},
		{name: "main explicitly included", brancher: config.Brancher{Branches: []string{"^main$"}}},
		{name: "main excluded", brancher: config.Brancher{SkipBranches: []string{"^main$"}}, wantError: true},
		{name: "release-only job", brancher: config.Brancher{Branches: []string{`release-\d+\.\d+`}}, wantError: true},
		{name: "invalid branch expression", brancher: config.Brancher{Branches: []string{"["}}, wantError: true},
		{name: "invalid skipped branch expression", brancher: config.Brancher{SkipBranches: []string{"["}}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePromotionBranches(config.Presubmit{Brancher: tc.brancher})

			if (err != nil) != tc.wantError {
				t.Errorf("branch selection error = %v, want error: %v", err, tc.wantError)
			}
		})
	}
}

func TestApplyPromotionStageUsesPhasedComputeAndReviewGatedFullNetwork(t *testing.T) {
	jobConfig := withStaged138AndRequired137()
	compute := promotionLane(t, &jobConfig, "pull-kubevirt-e2e-k8s-1.38-sig-compute")
	compute.AlwaysRun, compute.SkipReport = true, true

	applyPromotionStage(compute, "sig-compute", "trial")

	if compute.AlwaysRun || compute.SkipReport || !compute.Optional || compute.RunBeforeMerge || compute.Annotations[phaseAnnotation] != "1" {
		t.Errorf("compute trial has incorrect scheduling: %+v", compute)
	}
	network := promotionLane(t, &jobConfig, "pull-kubevirt-e2e-k8s-1.38-sig-network")
	network.Annotations = map[string]string{phaseAnnotation: "1"}

	applyPromotionStage(network, "sig-network", "required")

	if network.AlwaysRun || network.Optional || !network.RunBeforeMerge || network.Annotations[phaseAnnotation] != "" {
		t.Errorf("full network must remain required and review-gated: %+v", network)
	}
}

func newMinorSemver(major, minor string) *querier.SemVer {
	return &querier.SemVer{Major: major, Minor: minor, Patch: "0"}
}
