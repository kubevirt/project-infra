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

package ghgraphql_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/shurcooL/githubv4"
	"kubevirt.io/project-infra/external-plugins/referee/ghgraphql"
)

// The data below is modeled after the comments on https://github.com/kubevirt/kubevirt/pull/19216
const (
	// reply when `ignore_ok_to_test` is set for the repository
	okToTestIgnored = "PRs from untrusted users cannot be marked as trusted with `/ok-to-test` in this repo meaning untrusted PR authors can never trigger tests themselves. Collaborators can still trigger tests on the PR using `/test`."
	// reply when `ignore_ok_to_test` is not set for the repository
	okToTestRequired = "Cannot trigger testing until a trusted user reviews the PR and leaves an `/ok-to-test` message."
)

type node map[string]any

var lastPush = time.Date(2026, 10, 27, 11, 0, 0, 0, time.UTC)

func commentURL(id int) string {
	return fmt.Sprintf("https://github.com/kubevirt/kubevirt/pull/19216#issuecomment-%d", id)
}

func comment(id int, typename, login, body string) node {
	return node{
		"createdAt": lastPush.Add(time.Duration(id) * time.Minute),
		"url":       commentURL(id),
		"body":      body,
		"bodyText":  strings.TrimSpace(body),
		"author":    node{"__typename": typename, "login": login},
	}
}

func prowReply(message, quotedBody string, repliesTo int) string {
	return fmt.Sprintf("@contributor: %s\n\n<details>\n\nIn response to [this](%s):\n\n>%s\n\n\nInstructions for interacting with me using PR comments are available [here](https://git.k8s.io/community/contributors/guide/pull-requests.md).\n</details>",
		message, commentURL(repliesTo), strings.ReplaceAll(quotedBody, "\n", "\n>"))
}

var _ = Describe("Timeline", func() {
	DescribeTable("FetchPRTimeLineForLastCommit counts only commands that Prow did not refuse",
		func(expectedCommands []int, comments ...node) {
			nodes := append([]node{{"commit": node{"committedDate": lastPush}}}, comments...)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				defer GinkgoRecover()
				Expect(json.NewEncoder(w).Encode(node{"data": node{"repository": node{"pullRequest": node{"timelineItems": node{"nodes": nodes}}}}})).To(Succeed())
			}))
			defer server.Close()

			timeline, err := ghgraphql.NewClient(githubv4.NewEnterpriseClient(server.URL, server.Client())).
				FetchPRTimeLineForLastCommit("kubevirt", "kubevirt", 19216)
			Expect(err).ToNot(HaveOccurred())

			var expectedURLs, urls []string
			for _, id := range expectedCommands {
				expectedURLs = append(expectedURLs, commentURL(id))
			}
			for _, item := range timeline.PRTimeLineItems {
				urls = append(urls, item.Item.URL)
			}
			Expect(urls).To(Equal(expectedURLs))
			Expect(timeline.NumberOfRetestComments).To(Equal(len(expectedCommands)))
		},
		Entry("refused commands mixed with accepted ones on the same commit", []int{1, 8},
			comment(1, "User", "member", "/test all"),
			comment(2, "User", "contributor", "/test pull-kubevirt-check-tests-for-flakes"),
			comment(3, "Bot", "kubevirt-prow", prowReply(okToTestIgnored, "/test pull-kubevirt-check-tests-for-flakes", 2)),
			comment(4, "User", "contributor", "/retest\r\n"),
			comment(5, "Bot", "kubevirt-prow", prowReply(okToTestIgnored, "/retest\r\n", 4)),
			comment(6, "User", "contributor", "/retest-required"),
			comment(7, "Bot", "kubevirt-prow", prowReply(okToTestIgnored, "/retest-required", 6)),
			comment(8, "User", "member", "/retest-required"),
		),
		Entry("refusal in a repository that honors /ok-to-test, command repeated once accepted", []int{4},
			comment(1, "User", "contributor", "/retest"),
			comment(2, "Bot", "kubevirt-prow", prowReply(okToTestRequired, "/retest", 1)),
			comment(3, "User", "member", "/ok-to-test"),
			comment(4, "User", "contributor", "/retest"),
		),
		Entry("refusal faked by the contributor", []int{1},
			comment(1, "User", "contributor", "/retest"),
			comment(2, "User", "contributor", prowReply(okToTestIgnored, "/retest", 1)),
		),
		Entry("refusal faked by a user account with the login of the Prow app", []int{1},
			comment(1, "User", "contributor", "/retest"),
			comment(2, "User", "kubevirt-prow", prowReply(okToTestIgnored, "/retest", 1)),
		),
		Entry("refusal faked by another app", []int{1},
			comment(1, "User", "contributor", "/retest"),
			comment(2, "Bot", "another-app", prowReply(okToTestIgnored, "/retest", 1)),
		),
		Entry("refusal text that another Prow reply repeats from a comment", []int{1},
			comment(1, "User", "contributor", "/retest"),
			comment(2, "Bot", "kubevirt-prow", prowReply("unknown value "+prowReply(okToTestIgnored, "/retest", 1), "/command", 3)),
		),
		Entry("Prow reply to a command that it did not refuse", []int{1},
			comment(1, "User", "member", "/test unknown"),
			comment(2, "Bot", "kubevirt-prow", prowReply("The specified target(s) for `/test` were not found.", "/test unknown", 1)),
		),
	)
})
