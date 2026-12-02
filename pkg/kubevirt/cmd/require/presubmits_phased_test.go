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
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-test/deep"
	"github.com/spf13/cobra"
	"sigs.k8s.io/prow/pkg/config"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
)

func TestRequirePresubmitsPreservesActiveScheduling(t *testing.T) {
	for _, tc := range []struct {
		name  string
		sig   string
		phase string
	}{
		{name: "phase-one compute", sig: "sig-compute", phase: "1"},
		{name: "phase-one serial compute", sig: "sig-compute-serial", phase: "1"},
		{name: "phase-one storage", sig: "sig-storage", phase: "1"},
		{name: "later-phase operator", sig: "sig-operator", phase: "3"},
		{name: "review-gated full network", sig: "sig-network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := newMinorSemver("1", "37")
			job := config.Presubmit{
				JobBase:        config.JobBase{Name: "pull-kubevirt-e2e-k8s-1.37-" + tc.sig},
				AlwaysRun:      false,
				Optional:       false,
				RunBeforeMerge: true,
				Reporter:       config.Reporter{SkipReport: false},
			}
			if tc.phase != "" {
				job.Annotations = map[string]string{"phased.kubevirt.io/phase": tc.phase}
			}
			want := job.DeepCopy()
			jobConfig := config.JobConfig{
				PresubmitsStatic: map[string][]config.Presubmit{
					prowjobconfigs.OrgAndRepoForJobConfig: {job},
				},
			}

			for attempt := 1; attempt <= 2; attempt++ {
				updated, _ := updatePresubmitsAlwaysRunAndOptionalFields(&jobConfig, release)
				if updated {
					t.Errorf("attempt %d: already-active job was marked updated", attempt)
				}
				got := &jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][0]
				if diff := deep.Equal(got, want); len(diff) != 0 {
					t.Errorf("attempt %d: scheduling changed: %v", attempt, diff)
				}
			}
		})
	}
}

func TestRequirePresubmitsLeavesCurrentPhasedConfigurationUnchanged(t *testing.T) {
	const currentConfig = "../../../../github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-presubmits.yaml"
	before, err := os.ReadFile(currentConfig)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "presubmits.yaml")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repos/kubernetes/kubernetes/releases" {
			t.Errorf("unexpected GitHub request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `[{"tag_name":"v1.37.0","published_at":"2026-08-01T00:00:00Z"}]`); err != nil {
			t.Errorf("writing releases response: %v", err)
		}
	}))
	defer server.Close()

	previousFlags, previousOptions := flags.Options, requirePresubmitsOpts
	t.Cleanup(func() {
		flags.Options, requirePresubmitsOpts = previousFlags, previousOptions
	})
	flags.Options = flags.GlobalOptions{GitHubEndPoint: server.URL + "/"}
	requirePresubmitsOpts = requirePresubmitsOptions{jobConfigPathKubevirtPresubmits: path}

	for attempt := 1; attempt <= 2; attempt++ {
		if err := run(&cobra.Command{}, nil); err != nil {
			t.Fatalf("attempt %d: require presubmits: %v", attempt, err)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, before) {
			t.Errorf("attempt %d: requiring the existing phased configuration rewrote the file", attempt)
		}
	}
}

func TestDemotingPresubmitsTransfersOwnershipToReviewGating(t *testing.T) {
	release := newMinorSemver("1", "36")
	var jobs, want []config.Presubmit
	for _, sig := range []string{"sig-compute", "sig-compute-serial", "sig-network", "sig-operator", "sig-storage"} {
		job := config.Presubmit{
			JobBase:        config.JobBase{Name: "pull-kubevirt-e2e-k8s-1.36-" + sig},
			Optional:       false,
			RunBeforeMerge: true,
		}
		job.Annotations = map[string]string{
			"phased.kubevirt.io/phase": "1",
			"testgrid-dashboards":      "kubevirt-presubmits",
		}
		jobs = append(jobs, job)
		expected := job.DeepCopy()
		delete(expected.Annotations, "phased.kubevirt.io/phase")
		want = append(want, *expected)
	}
	current := createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-storage", false, false, false)
	current.Annotations = map[string]string{"phased.kubevirt.io/phase": "1"}
	current.RunBeforeMerge = true
	jobs = append(jobs, current)
	want = append(want, *current.DeepCopy())
	jobConfig := config.JobConfig{
		PresubmitsStatic: map[string][]config.Presubmit{
			prowjobconfigs.OrgAndRepoForJobConfig: jobs,
		},
	}

	setPresubmitsToRunBeforeMergeOnly(&jobConfig, release)

	if diff := deep.Equal(jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig], want); len(diff) != 0 {
		t.Errorf("previous-version ownership was not transferred to review gating: %v", diff)
	}
}
