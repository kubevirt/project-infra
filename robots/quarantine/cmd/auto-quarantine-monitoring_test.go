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

package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	flakestats "kubevirt.io/project-infra/pkg/flake-stats"
	"kubevirt.io/project-infra/pkg/flakefinder"
	"kubevirt.io/project-infra/pkg/searchci"
)

var _ = Describe("monitoring auto-quarantine", func() {
	const (
		monitoringTestName    = "[sig-monitoring] a flaky test"
		mainMonitoringLane    = "pull-kubevirt-e2e-k8s-1.37-sig-monitoring"
		releaseLaneSuffix     = "-1.10"
		releaseMonitoringLane = mainMonitoringLane + releaseLaneSuffix
	)

	When("aggregating daily flakefinder failures", func() {
		var (
			report        flakefinder.Params
			laneOptions   autoQuarantineOptions
			reportOptions *flakestats.ReportOptions
		)

		BeforeEach(func() {
			report = flakefinder.Params{
				StartOfReport: "2026-12-01T00:00:00Z",
				Tests:         []string{monitoringTestName},
				Data: map[string]map[string]*flakefinder.Details{
					monitoringTestName: {mainMonitoringLane: {Failed: 2}},
				},
			}
			stubFlakefinderReport(report)

			// An empty release suffix targets main.
			laneOptions = autoQuarantineOptions{
				matchingLaneRegexString: defaultMatchingLaneRegexString,
			}
			reportOptions = flakestats.NewDefaultReportOpts(
				flakestats.DaysInThePast(1),
				flakestats.FilterPeriodicJobRunResults(true),
				flakestats.MatchingLaneRegex(laneOptions.MatchingLaneRegexString()),
			)
			Expect(reportOptions.Validate()).To(Succeed())
		})

		It("includes monitoring failures from main when targeting main", func() {
			tests, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()

			Expect(err).ToNot(HaveOccurred())
			Expect(tests).To(ConsistOf(HaveField("Name", monitoringTestName)))
			Expect(tests[0].FailuresPerLane).To(HaveKey(mainMonitoringLane))
			Expect(tests[0].AllFailures.Sum).To(Equal(2))
		})

		It("excludes release monitoring failures when targeting main", func() {
			baseline, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Name", monitoringTestName)),
				"main monitoring must be accepted before checking release exclusion")

			report.Data[monitoringTestName] = map[string]*flakefinder.Details{
				releaseMonitoringLane: {Failed: 2},
			}
			stubFlakefinderReport(report)

			tests, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()

			Expect(err).ToNot(HaveOccurred())
			Expect(tests).To(BeEmpty())
		})

		It("includes release monitoring failures when targeting that release", func() {
			laneOptions.releaseLaneSuffix = releaseLaneSuffix
			reportOptions.MatchingLaneRegexString = laneOptions.MatchingLaneRegexString()
			Expect(reportOptions.Validate()).To(Succeed())
			report.Data[monitoringTestName] = map[string]*flakefinder.Details{
				releaseMonitoringLane: {Failed: 2},
			}
			stubFlakefinderReport(report)

			tests, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()

			Expect(err).ToNot(HaveOccurred())
			Expect(tests).To(ConsistOf(HaveField("Name", monitoringTestName)))
			Expect(tests[0].FailuresPerLane).To(HaveKey(releaseMonitoringLane))
		})

		It("excludes main monitoring failures when targeting a release", func() {
			laneOptions.releaseLaneSuffix = releaseLaneSuffix
			reportOptions.MatchingLaneRegexString = laneOptions.MatchingLaneRegexString()
			Expect(reportOptions.Validate()).To(Succeed())
			report.Data[monitoringTestName] = map[string]*flakefinder.Details{
				releaseMonitoringLane: {Failed: 2},
			}
			stubFlakefinderReport(report)
			baseline, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Name", monitoringTestName)),
				"release monitoring must be accepted before checking main exclusion")

			report.Data[monitoringTestName] = map[string]*flakefinder.Details{
				mainMonitoringLane: {Failed: 2},
			}
			stubFlakefinderReport(report)

			tests, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()

			Expect(err).ToNot(HaveOccurred())
			Expect(tests).To(BeEmpty())
		})

		It("excludes periodic monitoring failures", func() {
			baseline, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Name", monitoringTestName)),
				"presubmit monitoring must be accepted before checking periodic exclusion")

			report.Data[monitoringTestName] = map[string]*flakefinder.Details{
				"periodic-kubevirt-e2e-k8s-1.37-sig-monitoring": {Failed: 2},
			}
			stubFlakefinderReport(report)

			tests, err := flakestats.NewFlakeStatsAggregate(reportOptions).AggregateData()

			Expect(err).ToNot(HaveOccurred())
			Expect(tests).To(BeEmpty())
		})
	})

	When("selecting quarantine candidates", func() {
		var (
			candidate    *TestToQuarantine
			tests        flakestats.TopXTests
			reports      []Report
			requiredJobs map[string]struct{}
		)

		BeforeEach(func() {
			originalOptions := quarantineOpts.autoQuarantineOptions
			originalGetCandidate := getQuarantineCandidate
			DeferCleanup(func() {
				quarantineOpts.autoQuarantineOptions = originalOptions
				getQuarantineCandidate = originalGetCandidate
			})
			quarantineOpts.autoQuarantineOptions = autoQuarantineOptions{
				matchingLaneRegexString: defaultMatchingLaneRegexString,
				maxFailureAge:           72 * time.Hour,
				minRecentFailures:       2,
				minFailureInterval:      24 * time.Hour,
			}

			candidate = &TestToQuarantine{
				Test: flakestats.NewTopXTest(monitoringTestName),
				RelevantImpacts: []searchci.Impact{{
					URL:     "https://prow.ci.kubevirt.io/job-history/kubevirt-prow/pr-logs/directory/" + mainMonitoringLane,
					Percent: 6,
					BuildURLs: []searchci.JobBuildURL{
						{URL: "https://prow.ci.kubevirt.io/view/gs/kubevirt-prow/pr-logs/pull/1", Interval: 20 * time.Hour},
						{URL: "https://prow.ci.kubevirt.io/view/gs/kubevirt-prow/pr-logs/pull/2", Interval: 46 * time.Hour},
					},
				}},
			}
			getQuarantineCandidate = func(_ *flakestats.TopXTest, _ searchci.TimeRange) (*TestToQuarantine, error) {
				return candidate, nil
			}
			tests = flakestats.TopXTests{candidate.Test}
			reports = []Report{{SpecReports: []SpecReport{{
				LeafNodeText:            "a flaky test",
				ContainerHierarchyTexts: []string{"[sig-monitoring]"},
			}}}}
			// Keep required status constant when checking branch exclusion.
			requiredJobs = map[string]struct{}{
				mainMonitoringLane:    {},
				releaseMonitoringLane: {},
			}
		})

		It("selects required main monitoring with two recent failures 26 hours apart", func() {
			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(ConsistOf(HaveField("Test.Name", monitoringTestName)))
			Expect(selected[0].RelevantImpacts).To(ConsistOf(HaveField("URL", HaveSuffix(mainMonitoringLane))))
			Expect(selected[0].SpecReport).ToNot(BeNil())
		})

		It("rejects otherwise eligible monitoring when its lane is optional", func() {
			baseline, err := determineTestsForQuarantine(tests, reports, requiredJobs)
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Test.Name", monitoringTestName)),
				"required monitoring must be selected before checking optional status")

			delete(requiredJobs, mainMonitoringLane)

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(BeEmpty())
		})

		It("rejects otherwise eligible monitoring when both failures are older than 72 hours", func() {
			baseline, err := determineTestsForQuarantine(tests, reports, requiredJobs)
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Test.Name", monitoringTestName)),
				"recent failures must qualify before checking stale failures")

			candidate.RelevantImpacts[0].BuildURLs[0].Interval = 96 * time.Hour
			candidate.RelevantImpacts[0].BuildURLs[1].Interval = 120 * time.Hour

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(BeEmpty())
		})

		It("rejects otherwise eligible monitoring when only one recent failure remains", func() {
			baseline, err := determineTestsForQuarantine(tests, reports, requiredJobs)
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Test.Name", monitoringTestName)),
				"two recent failures must qualify before reducing the failure count")

			candidate.RelevantImpacts[0].BuildURLs = candidate.RelevantImpacts[0].BuildURLs[:1]

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(BeEmpty())
		})

		It("rejects otherwise eligible monitoring when recent failures are less than 24 hours apart", func() {
			baseline, err := determineTestsForQuarantine(tests, reports, requiredJobs)
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Test.Name", monitoringTestName)),
				"spread-out failures must qualify before checking a shorter interval")

			candidate.RelevantImpacts[0].BuildURLs[1].Interval = 38 * time.Hour

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(BeEmpty())
		})

		It("rejects required release monitoring when targeting main", func() {
			baseline, err := determineTestsForQuarantine(tests, reports, requiredJobs)
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Test.Name", monitoringTestName)),
				"main monitoring must qualify before checking release exclusion")

			candidate.RelevantImpacts[0].URL = "https://prow.ci.kubevirt.io/job-history/kubevirt-prow/pr-logs/directory/" + releaseMonitoringLane

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(BeEmpty())
		})

		It("selects required release monitoring when targeting that release", func() {
			quarantineOpts.releaseLaneSuffix = releaseLaneSuffix
			candidate.RelevantImpacts[0].URL = "https://prow.ci.kubevirt.io/job-history/kubevirt-prow/pr-logs/directory/" + releaseMonitoringLane

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(ConsistOf(HaveField("Test.Name", monitoringTestName)))
			Expect(selected[0].RelevantImpacts[0].URL).To(HaveSuffix(releaseMonitoringLane))
		})

		It("rejects required main monitoring when targeting a release", func() {
			quarantineOpts.releaseLaneSuffix = releaseLaneSuffix
			candidate.RelevantImpacts[0].URL = "https://prow.ci.kubevirt.io/job-history/kubevirt-prow/pr-logs/directory/" + releaseMonitoringLane
			baseline, err := determineTestsForQuarantine(tests, reports, requiredJobs)
			Expect(err).ToNot(HaveOccurred())
			Expect(baseline).To(ConsistOf(HaveField("Test.Name", monitoringTestName)),
				"release monitoring must qualify before checking main exclusion")

			candidate.RelevantImpacts[0].URL = "https://prow.ci.kubevirt.io/job-history/kubevirt-prow/pr-logs/directory/" + mainMonitoringLane

			selected, err := determineTestsForQuarantine(tests, reports, requiredJobs)

			Expect(err).ToNot(HaveOccurred())
			Expect(selected).To(BeEmpty())
		})
	})
})

func stubFlakefinderReport(report flakefinder.Params) {
	body, err := json.Marshal(report)
	Expect(err).ToNot(HaveOccurred())

	originalClient := http.DefaultClient
	DeferCleanup(func() { http.DefaultClient = originalClient })
	http.DefaultClient = &http.Client{Transport: flakefinderReportTransport{body: body}}
}

type flakefinderReportTransport struct {
	body []byte
}

func (t flakefinderReportTransport) RoundTrip(_ *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(t.body)),
		Header:     make(http.Header),
	}, nil
}
