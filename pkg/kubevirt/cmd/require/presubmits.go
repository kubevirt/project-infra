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
	"context"
	"fmt"
	"os"
	"strings"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
	kvgithub "kubevirt.io/project-infra/pkg/kubevirt/github"
	"kubevirt.io/project-infra/pkg/kubevirt/log"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
	"kubevirt.io/project-infra/pkg/querier"

	"github.com/spf13/cobra"

	"sigs.k8s.io/prow/pkg/config"
)

type requirePresubmitsOptions struct {
	jobConfigPathKubevirtPresubmits string
	stage                           string
	k8sReleaseSemver                string
}

func (o requirePresubmitsOptions) Validate() error {
	if info, err := os.Stat(o.jobConfigPathKubevirtPresubmits); err != nil {
		return fmt.Errorf("jobConfigPathKubevirtPresubmits is required: %v", err)
	} else if info.IsDir() {
		return fmt.Errorf("jobConfigPathKubevirtPresubmits must be a file")
	}
	if o.stage != "" && o.stage != "trial" && o.stage != "required" {
		return fmt.Errorf("stage must be trial or required")
	}
	if o.k8sReleaseSemver != "" && !querier.SemVerMinorRegex.MatchString(o.k8sReleaseSemver) {
		return fmt.Errorf("k8s-release-semver must be a Kubernetes major.minor version")
	}
	return nil
}

const shortUsage = "kubevirt require presubmits moves presubmit job definitions for kubevirt to being required to merge"

var requirePresubmitsCommand = &cobra.Command{
	Use:   "presubmits",
	Short: shortUsage,
	Long: fmt.Sprintf(`%s

For the managed lanes (%s), --stage=trial activates optional reporting phases
after provider readiness is reviewed. --stage=required promotes an activated
trial, preserves Tide batch selection, and rotates previous-version coverage.
The full network lane stays review-gated; network smoke belongs to phase 1.

Without --stage the command only validates an already-required cohort.
Repeated requests for the same stage are no-ops, and trial never downgrades
required coverage. The default target is the latest stable Kubernetes release;
--k8s-release-semver selects an explicit major.minor for reproducible local runs.
`, shortUsage, strings.Join(prowjobconfigs.PresubmitSigNames, ", ")),
	RunE: run,
}

var requirePresubmitsOpts = requirePresubmitsOptions{}

func RequirePresubmitsCommand() *cobra.Command {
	return requirePresubmitsCommand
}

func init() {
	requirePresubmitsCommand.PersistentFlags().StringVar(&requirePresubmitsOpts.jobConfigPathKubevirtPresubmits, "job-config-path-kubevirt-presubmits", "github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-presubmits.yaml", "The directory of the kubevirt presubmit job definitions")
	requirePresubmitsCommand.PersistentFlags().StringVar(&requirePresubmitsOpts.stage, "stage", "", "Desired rollout stage: trial or required; omitted only validates required coverage")
	requirePresubmitsCommand.PersistentFlags().StringVar(&requirePresubmitsOpts.k8sReleaseSemver, "k8s-release-semver", "", "Explicit Kubernetes major.minor version; defaults to latest stable")
}

func run(cmd *cobra.Command, args []string) error {
	err := flags.ParseFlags(cmd, args, requirePresubmitsOpts)
	if err != nil {
		return err
	}

	ctx := context.Background()
	jobConfig, err := config.ReadJobConfig(requirePresubmitsOpts.jobConfigPathKubevirtPresubmits)
	if err != nil {
		return fmt.Errorf("failed to read jobconfig %s: %v", requirePresubmitsOpts.jobConfigPathKubevirtPresubmits, err)
	}

	var latestReleaseSemver *querier.SemVer
	if requirePresubmitsOpts.k8sReleaseSemver != "" {
		version := querier.SemVerMinorRegex.FindStringSubmatch(requirePresubmitsOpts.k8sReleaseSemver)
		latestReleaseSemver = &querier.SemVer{Major: version[1], Minor: version[2], Patch: "0"}
	} else {
		client, err := kvgithub.NewGitHubClient(ctx)
		if err != nil {
			return err
		}
		releases, _, err := client.Repositories.ListReleases(ctx, "kubernetes", "kubernetes", nil)
		if err != nil {
			return fmt.Errorf("failed to list releases: %v", err)
		}
		releases = querier.ValidReleases(releases)
		if len(releases) == 0 {
			log.Log().Info("No release found, nothing to do.")
			return nil
		}
		latestReleaseSemver = querier.ParseRelease(releases[0])
	}

	updated, err := reconcilePresubmits(&jobConfig, latestReleaseSemver, requirePresubmitsOpts.stage)
	if err != nil {
		return err
	}
	if !updated {
		if flags.Options.DryRun {
			original, err := os.ReadFile(requirePresubmitsOpts.jobConfigPathKubevirtPresubmits)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(original)
			return err
		}
		log.Log().Infof("presubmit jobs for %v weren't modified, nothing to do.", latestReleaseSemver)
		return nil
	}

	source, err := os.ReadFile(requirePresubmitsOpts.jobConfigPathKubevirtPresubmits)
	if err != nil {
		return err
	}
	marshalledConfig, err := prowjobconfigs.EditJobConfig(source, func(current *config.JobConfig) error {
		*current = jobConfig
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to marshall jobconfig %s: %v", requirePresubmitsOpts.jobConfigPathKubevirtPresubmits, err)
	}

	if flags.Options.DryRun {
		_, err = os.Stdout.Write(marshalledConfig)
		if err != nil {
			return fmt.Errorf("failed to write jobconfig %s: %v", requirePresubmitsOpts.jobConfigPathKubevirtPresubmits, err)
		}
		return nil
	}

	err = os.WriteFile(requirePresubmitsOpts.jobConfigPathKubevirtPresubmits, marshalledConfig, os.ModePerm)
	if err != nil {
		return fmt.Errorf("failed to write jobconfig %s: %v", requirePresubmitsOpts.jobConfigPathKubevirtPresubmits, err)
	}
	return nil
}

func setPresubmitsToRunBeforeMergeOnly(jobConfig *config.JobConfig, releaseSemver *querier.SemVer) {
	jobsToCheck := map[string]string{}
	for _, sigName := range prowjobconfigs.PresubmitSigNames {
		jobsToCheck[prowjobconfigs.CreatePresubmitJobName(releaseSemver, sigName)] = sigName
	}

	for index := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		job := &jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][index]
		name := job.Name
		sig, exists := jobsToCheck[name]
		if !exists {
			continue
		}

		delete(job.Annotations, "phased.kubevirt.io/phase")

		if job.AlwaysRun {
			job.AlwaysRun = false
		}

		if sig == "sig-network-smoke" {
			job.Optional = true
		}
		job.RunBeforeMerge = !job.Optional
		if sig == "sig-network" {
			setNetworkSmokeEnv(job, false)
		}
	}
}
