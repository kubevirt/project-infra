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

package check

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
	"sigs.k8s.io/prow/pkg/config"
	"sigs.k8s.io/yaml"

	"kubevirt.io/project-infra/pkg/kubevirt/cmd/flags"
	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
)

var _ = Describe("phase scheduling validation", func() {
	DescribeTable("accepts valid execution ownership", func(job config.Presubmit) {
		jobConfig := jobsWithPhaseZeroStarter(job)

		errs := validatePhaseScheduling(&jobConfig)

		Expect(errs).To(BeEmpty())
	},
		Entry("initial always-run phase", phaseJob("0", config.Presubmit{AlwaysRun: true})),
		Entry("required phase one", phaseJob("1", config.Presubmit{RunBeforeMerge: true})),
		Entry("noncontiguous later phase", phaseJob("3", config.Presubmit{RunBeforeMerge: true})),
		Entry("explicit optional trial", phaseJob("1", config.Presubmit{Optional: true})),
		Entry("unannotated review-gated job", config.Presubmit{
			JobBase: config.JobBase{Name: "full-network"}, RunBeforeMerge: true,
		}),
	)

	DescribeTable("rejects unsafe execution ownership", func(job config.Presubmit, field string) {
		baseline := jobsWithPhaseZeroStarter(phaseJob("1", config.Presubmit{RunBeforeMerge: true}))
		Expect(validatePhaseScheduling(&baseline)).To(BeEmpty(), "the eligible baseline must be accepted")
		jobConfig := jobsWithPhaseZeroStarter(job)

		errs := validatePhaseScheduling(&jobConfig)

		Expect(errs).To(ContainElement(And(ContainSubstring(job.Name), ContainSubstring(field))))
	},
		Entry("always-run phase one", phaseJob("1", config.Presubmit{AlwaysRun: true, RunBeforeMerge: true}), "always_run"),
		Entry("always-run later phase", phaseJob("3", config.Presubmit{AlwaysRun: true, RunBeforeMerge: true}), "always_run"),
		Entry("nonreporting initial phase", phaseJob("0", config.Presubmit{
			AlwaysRun: true, Reporter: config.Reporter{SkipReport: true},
		}), "skip_report"),
		Entry("nonreporting later phase", phaseJob("1", config.Presubmit{
			RunBeforeMerge: true, Reporter: config.Reporter{SkipReport: true},
		}), "skip_report"),
		Entry("required later phase missing batch selection", phaseJob("1", config.Presubmit{}), "run_before_merge"),
		Entry("invalid phase annotation", phaseJob("invalid", config.Presubmit{RunBeforeMerge: true}), "phased.kubevirt.io/phase"),
		Entry("empty phase annotation", phaseJob("", config.Presubmit{RunBeforeMerge: true}), "phased.kubevirt.io/phase"),
	)

	It("permits a first configured phase other than zero", func() {
		jobConfig := config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
			prowjobconfigs.OrgAndRepoForJobConfig: {phaseJob("2", config.Presubmit{AlwaysRun: true})},
		}}

		Expect(validatePhaseScheduling(&jobConfig)).To(BeEmpty())
	})

	It("rejects unsafe phase settings through the command without modifying the input", func() {
		jobConfig, err := config.ReadJobConfig("../../../../github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-presubmits.yaml")
		Expect(err).NotTo(HaveOccurred())
		path := filepath.Join(GinkgoT().TempDir(), "presubmits.yaml")
		previousFlags, previousOptions := flags.Options, checkPresubmitsOpts
		DeferCleanup(func() {
			flags.Options, checkPresubmitsOpts = previousFlags, previousOptions
		})
		flags.Options = flags.GlobalOptions{}
		checkPresubmitsOpts = checkPresubmitsOptions{jobConfigPathKubevirtPresubmits: path}
		content, err := yaml.Marshal(&jobConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(path, content, 0600)).To(Succeed())
		Expect(ValidatePresubmits(&jobConfig)).To(Succeed())
		Expect(runCheckPresubmits(&cobra.Command{}, nil)).To(Succeed(), "current configuration is the valid baseline")
		found := false
		for index := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
			job := &jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig][index]
			if job.Name == "pull-kubevirt-e2e-k8s-1.37-sig-compute" {
				Expect(job.AlwaysRun).To(BeFalse())
				job.AlwaysRun = true
				found = true
			}
		}
		Expect(found).To(BeTrue(), "regression lane must exist")
		content, err = yaml.Marshal(&jobConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(path, content, 0600)).To(Succeed())

		err = runCheckPresubmits(&cobra.Command{}, nil)

		Expect(err).To(MatchError(ContainSubstring("always_run")))
		after, readErr := os.ReadFile(path)
		Expect(readErr).NotTo(HaveOccurred())
		Expect(after).To(Equal(content))
	})
})

func phaseJob(phase string, job config.Presubmit) config.Presubmit {
	job.Name = "pull-example-phased"
	job.Annotations = map[string]string{"phased.kubevirt.io/phase": phase}
	return job
}

func jobsWithPhaseZeroStarter(job config.Presubmit) config.JobConfig {
	return config.JobConfig{PresubmitsStatic: map[string][]config.Presubmit{
		prowjobconfigs.OrgAndRepoForJobConfig: {
			{
				JobBase: config.JobBase{
					Name: "build", Annotations: map[string]string{"phased.kubevirt.io/phase": "0"},
				},
				AlwaysRun: true,
			},
			job,
		},
	}}
}
