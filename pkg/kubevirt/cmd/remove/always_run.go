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

package remove

import (
	"context"
	"fmt"
	"os"
	"strings"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
	kvgithub "kubevirt.io/project-infra/pkg/kubevirt/github"
	"kubevirt.io/project-infra/pkg/kubevirt/log"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
	"kubevirt.io/project-infra/pkg/kubevirt/release"
	"kubevirt.io/project-infra/pkg/querier"

	"github.com/spf13/cobra"
	"sigs.k8s.io/prow/pkg/config"
)

type removeAlwaysRunOptions struct {
	jobConfigPathKubevirtPresubmits string
	force                           bool
}

func (o removeAlwaysRunOptions) Validate() error {
	if _, err := os.Stat(o.jobConfigPathKubevirtPresubmits); os.IsNotExist(err) {
		return fmt.Errorf("jobConfigPathKubevirtPresubmits is required: %v", err)
	}
	return nil
}

const (
	shortAlwaysRunUsage = "kubevirt remove always_run deactivates presubmits for unsupported kubevirtci providers"
)

var removeAlwaysRunCommand = &cobra.Command{
	Use:   "always_run",
	Short: shortAlwaysRunUsage,
	Long: fmt.Sprintf(`%s

For each of the presubmit lanes (%s)
it disables automatic execution and merge requirements on jobs that contain
"old" k8s versions. From kubevirt standpoint an old k8s version is one
that is older than one of the three minor versions including the
currently released k8s version at the time of the check.

Example:

* k8s 1.22 is the current stable version
* job definitions exist for k8s 1.22, 1.21, 1.20
* presubmits for 1.22 have required, reporting replacement coverage
* job definitions exist for 1.19 k8s version 

The 1.19 presubmits become optional, stop running before merge, and lose phase
membership. They remain available for manual testing until removed.

See kubevirt k8s version compatibility: https://github.com/kubevirt/kubevirt/blob/main/docs/kubernetes-compatibility.md#kubernetes-version-compatibility 
`, shortAlwaysRunUsage, strings.Join(prowjobconfigs.PresubmitSigNames, ", ")),
	RunE: runAlwaysRunCommand,
}

var removeAlwaysRunOpts = removeAlwaysRunOptions{}

func RemoveAlwaysRunCommand() *cobra.Command {
	return removeAlwaysRunCommand
}

func init() {
	removeAlwaysRunCommand.PersistentFlags().StringVar(&removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits, "job-config-path-kubevirt-presubmits", "", "The directory of the kubevirt presubmit job definitions")
	removeAlwaysRunCommand.PersistentFlags().BoolVar(&removeAlwaysRunOpts.force, "force", false, "skip replacement coverage validation and deactivate immediately")
}

func runAlwaysRunCommand(cmd *cobra.Command, args []string) error {
	err := flags.ParseFlags(cmd, args, removeAlwaysRunOpts)
	if err != nil {
		return err
	}

	ctx := context.Background()
	client, err := kvgithub.NewGitHubClient(ctx)
	if err != nil {
		return err
	}

	jobConfig, err := config.ReadJobConfig(removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits)
	if err != nil {
		return fmt.Errorf("failed to read jobconfig %s: %v", removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits, err)
	}

	releases, _, err := client.Repositories.ListReleases(ctx, "kubernetes", "kubernetes", nil)
	if err != nil {
		return fmt.Errorf("failed to list releases: %v", err)
	}
	releases = querier.ValidReleases(releases)
	allReleases := release.AsSemVers(releases)
	latestMinorReleases := release.GetLatestMinorReleases(allReleases)
	if len(latestMinorReleases) < fourReleasesRequiredAtMinimum {
		log.Log().Info("Not enough minor releases found, nothing to do.")
		return nil
	}

	if !removeAlwaysRunOpts.force {
		result, message := ensureSigJobsDoAlwaysRun(jobConfig, latestMinorReleases[0])
		if result != ALL_JOBS_DO_ALWAYS_RUN {
			log.Log().Infof("Replacement presubmits for k8s %s are not ready, nothing to do.\n%s", latestMinorReleases[0], message)
			return nil
		}
	}

	targetReleaseSemver := latestMinorReleases[3]
	log.Log().Infof("Targeting release %v", targetReleaseSemver)

	updated := updatePresubmitsAlwaysRunField(&jobConfig, targetReleaseSemver)
	if !updated && !flags.Options.DryRun {
		log.Log().Info(fmt.Sprintf("presubmit jobs for %v weren't modified, nothing to do.", targetReleaseSemver))
		return nil
	}

	source, err := os.ReadFile(removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits)
	if err != nil {
		return err
	}
	marshalledConfig, err := prowjobconfigs.EditJobConfig(source, func(current *config.JobConfig) error {
		*current = jobConfig
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to marshall jobconfig %s: %v", removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits, err)
	}

	if flags.Options.DryRun {
		_, err = os.Stdout.Write(marshalledConfig)
		if err != nil {
			return fmt.Errorf("failed to write jobconfig %s: %v", removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits, err)
		}
		return nil
	}

	err = os.WriteFile(removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits, marshalledConfig, os.ModePerm)
	if err != nil {
		return fmt.Errorf("failed to write jobconfig %s: %v", removeAlwaysRunOpts.jobConfigPathKubevirtPresubmits, err)
	}
	return nil
}

func updatePresubmitsAlwaysRunField(jobConfig *config.JobConfig, latestReleaseSemver *querier.SemVer) (updated bool) {
	jobsToCheck := map[string]string{}
	for _, sigName := range prowjobconfigs.PresubmitSigNames {
		jobsToCheck[prowjobconfigs.CreatePresubmitJobName(latestReleaseSemver, sigName)] = ""
	}

	for index := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		job := &jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][index]
		name := job.Name
		if _, exists := jobsToCheck[name]; !exists {
			continue
		}

		_, phased := job.Annotations["phased.kubevirt.io/phase"]
		if job.AlwaysRun || phased || !job.Optional || job.RunBeforeMerge {
			job.AlwaysRun = false
			job.Optional = true
			job.RunBeforeMerge = false
			delete(job.Annotations, "phased.kubevirt.io/phase")
			updated = true
		}
	}

	return
}

type latestJobsAlwaysRunCheckResult int

const (
	NOT_ALL_ALWAYS_RUN_JOBS_EXIST latestJobsAlwaysRunCheckResult = iota
	NOT_ALL_JOBS_DO_ALWAYS_RUN
	ALL_JOBS_DO_ALWAYS_RUN
)

func ensureSigJobsDoAlwaysRun(jobConfigKubevirtPresubmits config.JobConfig, release *querier.SemVer) (result latestJobsAlwaysRunCheckResult, message string) {
	coverage, message := ensureSigJobsAreRequired(jobConfigKubevirtPresubmits, release)
	switch coverage {
	case NOT_ALL_JOBS_EXIST:
		return NOT_ALL_ALWAYS_RUN_JOBS_EXIST, message
	case NOT_ALL_JOBS_ARE_REQUIRED:
		return NOT_ALL_JOBS_DO_ALWAYS_RUN, message
	default:
		return ALL_JOBS_DO_ALWAYS_RUN, message
	}
}
