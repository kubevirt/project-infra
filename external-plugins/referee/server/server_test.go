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

package server

import (
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/mock"
	"kubevirt.io/project-infra/external-plugins/referee/ghgraphql"
	"sigs.k8s.io/prow/pkg/github"

	"kubevirt.io/project-infra/pkg/testutils"
)

const (
	org      = "org"
	repo     = "repo"
	prNumber = 1742
	user     = "user"
	botuser  = testutils.Bot
)

type fakeGitHubClient struct {
	mock.Mock
	testutils.FakeClient
	isMemberErr error
}

func newFakeGitHubClient() *fakeGitHubClient {
	return &fakeGitHubClient{}
}

func (_m *fakeGitHubClient) CreateComment(org, repo string, number int, comment string) error {
	arguments := _m.Called(org, repo, number, comment)
	return arguments.Error(0)
}

func (_m *fakeGitHubClient) IsMember(org, user string) (bool, error) {
	if _m.isMemberErr != nil {
		return false, _m.isMemberErr
	}
	return _m.FakeClient.IsMember(org, user)
}

type fakeGitHubGraphQLClient struct {
	mock.Mock
}

func newFakeGitHubGraphQLClient() *fakeGitHubGraphQLClient {
	return &fakeGitHubGraphQLClient{}
}

func (_m *fakeGitHubGraphQLClient) FetchPRTimeLineForLastCommit(org string, repo string, prNumber int) (ghgraphql.PRTimelineForLastCommit, error) {
	arguments := _m.Called(org, repo, prNumber)
	return arguments.Get(0).(ghgraphql.PRTimelineForLastCommit), arguments.Error(1)
}

func (_m *fakeGitHubGraphQLClient) FetchPRLabels(org string, repo string, prNumber int) (ghgraphql.PRLabels, error) {
	arguments := _m.Called(org, repo, prNumber)
	return arguments.Get(0).(ghgraphql.PRLabels), arguments.Error(1)
}

func (_m *fakeGitHubGraphQLClient) FetchOpenApprovedAndLGTMedPRs(org string, repo string) (ghgraphql.PullRequests, error) {
	arguments := _m.Called(org, repo, prNumber)
	return arguments.Get(0).(ghgraphql.PullRequests), arguments.Error(1)
}

var _ = Describe("", func() {
	Context("handlePullRequestComment", func() {
		var server Server
		var mockGitHubClient *fakeGitHubClient
		var mockGitHubGraphQLClient *fakeGitHubGraphQLClient
		BeforeEach(func() {
			entry := logrus.StandardLogger().WithFields(map[string]interface{}{"type": "testlogger"})
			mockGitHubClient = newFakeGitHubClient()
			mockGitHubGraphQLClient = newFakeGitHubGraphQLClient()
			server = Server{
				TokenGenerator:  nil,
				Log:             entry,
				GithubClient:    mockGitHubClient,
				GHGraphQLClient: mockGitHubGraphQLClient,
				DryRun:          false,
			}
		})
		It("doesn't handle other action", func() {
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionDeleted,
				Issue:  github.Issue{},
				Comment: github.IssueComment{
					User: github.User{Login: user},
				},
				Repo: github.Repo{},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("doesn't handle issue comment", func() {
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue:  github.Issue{},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is an issue comment

/help-wanted
`,
				},
				Repo: github.Repo{},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("doesn't handle comment if it doesn't contain a test command", func() {
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment on a pull request but not a test command

/help-wanted
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("fetches number of retests on test-all comment, but doesn't post comment since not enough retest comments found", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber,
			).Return(
				ghgraphql.PRTimelineForLastCommit{NumberOfRetestComments: 4}, nil,
			)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment triggering a test on a pull request

/test all
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("fetches number of retests on test-all comment, then posts comment", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber).Return(ghgraphql.PRTimelineForLastCommit{NumberOfRetestComments: 5}, nil)
			mockGitHubGraphQLClient.On("FetchPRLabels", org, repo, prNumber).Return(ghgraphql.PRLabels{}, nil)
			mockGitHubClient.On("CreateComment", org, repo, prNumber, mock.Anything).Return(nil)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment triggering a test on a pull request

/test all
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("fetches number of retests on retest-required comment, then posts comment", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber).Return(ghgraphql.PRTimelineForLastCommit{NumberOfRetestComments: 5}, nil)
			mockGitHubGraphQLClient.On("FetchPRLabels", org, repo, prNumber).Return(ghgraphql.PRLabels{}, nil)
			mockGitHubClient.On("CreateComment", org, repo, prNumber, mock.Anything).Return(nil)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment triggering a test on a pull request

/retest-required
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("fetches number of retests on retest-required comment, but doesn't post comment if previous hold from botuser present", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber,
			).Return(
				ghgraphql.PRTimelineForLastCommit{
					NumberOfRetestComments: 5,
					WasHeld:                true,
					PRTimeLineItems: []ghgraphql.PRTimeLineItem{
						{
							ItemType: ghgraphql.HoldComment,
							Item: ghgraphql.TimelineItem{
								IssueCommentFragment: ghgraphql.IssueCommentFragment{
									Author: ghgraphql.Author{
										Login: botuser,
									},
								},
							},
						},
					},
				}, nil,
			)
			mockGitHubGraphQLClient.On("FetchPRLabels", org, repo, prNumber).Return(ghgraphql.PRLabels{
				IsHoldPresent: false,
			}, nil)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment triggering a test on a pull request

/retest-required
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("fetches number of retests on retest-required comment and posts comment if previous hold from other user but no hold currently present", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber,
			).Return(
				ghgraphql.PRTimelineForLastCommit{
					NumberOfRetestComments: 5,
					WasHeld:                true,
					PRTimeLineItems: []ghgraphql.PRTimeLineItem{
						{
							ItemType: ghgraphql.HoldComment,
							Item: ghgraphql.TimelineItem{
								IssueCommentFragment: ghgraphql.IssueCommentFragment{
									Author: ghgraphql.Author{
										Login: user,
									},
								},
							},
						},
					},
				}, nil,
			)
			mockGitHubGraphQLClient.On(
				"FetchPRLabels", org, repo, prNumber,
			).Return(
				ghgraphql.PRLabels{
					IsHoldPresent: false,
				},
				nil,
			)
			mockGitHubClient.On("CreateComment", org, repo, prNumber, mock.Anything).Return(nil)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment triggering a test on a pull request

/retest-required
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("fetches number of retests on retest-required comment and does not post comment if a hold is currently present", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber,
			).Return(
				ghgraphql.PRTimelineForLastCommit{
					NumberOfRetestComments: 5,
					WasHeld:                true,
					PRTimeLineItems: []ghgraphql.PRTimeLineItem{
						{
							ItemType: ghgraphql.HoldComment,
							Item: ghgraphql.TimelineItem{
								IssueCommentFragment: ghgraphql.IssueCommentFragment{
									Author: ghgraphql.Author{
										Login: user,
									},
								},
							},
						},
					},
				}, nil,
			)
			mockGitHubGraphQLClient.On(
				"FetchPRLabels", org, repo, prNumber,
			).Return(
				ghgraphql.PRLabels{
					IsHoldPresent: true,
				},
				nil,
			)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: user},
					Body: `This is a comment triggering a test on a pull request

/retest-required
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("handles test-all comment if the bot user is the commenter", func() {
			mockGitHubGraphQLClient.On(
				"FetchPRTimeLineForLastCommit", org, repo, prNumber).Return(ghgraphql.PRTimelineForLastCommit{NumberOfRetestComments: 5}, nil)
			mockGitHubGraphQLClient.On("FetchPRLabels", org, repo, prNumber).Return(ghgraphql.PRLabels{}, nil)
			mockGitHubClient.On("CreateComment", org, repo, prNumber, mock.Anything).Return(nil)
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: botuser},
					Body: `This is a comment triggering a test on a pull request

/test all
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})
		It("doesn't handle comment if the bot user is the commenter but there's no test trigger", func() {
			Expect(server.handlePullRequestComment(github.IssueCommentEvent{
				Action: github.IssueCommentActionCreated,
				Issue: github.Issue{
					Number:      prNumber,
					PullRequest: &struct{}{},
				},
				Comment: github.IssueComment{
					User: github.User{Login: botuser},
					Body: `This is a comment asking for help on the test plugin

/test ?
`,
				},
				Repo: github.Repo{
					Owner: github.User{Login: org},
					Name:  repo,
				},
				GUID: "",
			})).ShouldNot(HaveOccurred())
			mockGitHubGraphQLClient.AssertExpectations(GinkgoT())
			mockGitHubClient.AssertExpectations(GinkgoT())
		})

		// Prow answers a refused command only after referee has seen it, thus the
		// timeline still contains the command that is being handled.
		const (
			member       = "member"
			collaborator = "collaborator"
			contributor  = "contributor"
		)
		retestBy := func(typename, login string) ghgraphql.PRTimeLineItem {
			return ghgraphql.PRTimeLineItem{
				ItemType: ghgraphql.RetestComment,
				Item: ghgraphql.TimelineItem{
					IssueCommentFragment: ghgraphql.IssueCommentFragment{
						Author: ghgraphql.Author{Typename: typename, Login: login},
					},
				},
			}
		}
		at := func(createdAt time.Time, item ghgraphql.PRTimeLineItem) ghgraphql.PRTimeLineItem {
			item.Item.IssueCommentFragment.CreatedAt = createdAt
			return item
		}
		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		DescribeTable("reaches the limit of three with commands that have no answer from Prow",
			func(expectHold bool, prAuthor string, labels []ghgraphql.Label, isMemberErr error, items ...ghgraphql.PRTimeLineItem) {
				server.MaximumNumberOfAllowedRetestComments = 3
				mockGitHubClient.OrgMembers = map[string][]string{org: {member}}
				mockGitHubClient.Collaborators = []string{collaborator}
				mockGitHubClient.isMemberErr = isMemberErr
				mockGitHubGraphQLClient.On("FetchPRTimeLineForLastCommit", org, repo, prNumber).Return(ghgraphql.PRTimelineForLastCommit{
					NumberOfRetestComments: len(items),
					PRTimeLineItems:        items,
				}, nil)
				mockGitHubGraphQLClient.On("FetchPRLabels", org, repo, prNumber).Return(ghgraphql.PRLabels{Labels: labels}, nil)
				mockGitHubClient.On("CreateComment", org, repo, prNumber, mock.Anything).Return(nil)

				Expect(server.handlePullRequestComment(github.IssueCommentEvent{
					Action: github.IssueCommentActionCreated,
					Issue: github.Issue{
						Number:      prNumber,
						PullRequest: &struct{}{},
						User:        github.User{Login: prAuthor},
					},
					Comment: github.IssueComment{
						User:      github.User{Login: items[len(items)-1].Item.Author.Login},
						Body:      "/retest",
						CreatedAt: items[len(items)-1].Item.IssueCommentFragment.CreatedAt,
					},
					Repo: github.Repo{Owner: github.User{Login: org}, Name: repo},
				})).To(Succeed())

				expectedComments := 0
				if expectHold {
					expectedComments = 1
				}
				mockGitHubClient.AssertNumberOfCalls(GinkgoT(), "CreateComment", expectedComments)
			},
			Entry("no hold if Prow will refuse the last command", false, contributor, nil, nil,
				retestBy("User", member), retestBy("User", member), retestBy("User", contributor)),
			Entry("no hold if Prow will refuse several commands sent in quick succession", false, contributor, nil, nil,
				retestBy("User", member), retestBy("User", contributor), retestBy("User", contributor), retestBy("User", member)),
			Entry("hold if enough other commands remain", true, contributor, nil, nil,
				retestBy("User", member), retestBy("User", contributor), retestBy("User", member), retestBy("User", member)),
			Entry("hold if the commenters are org members or collaborators", true, contributor, nil, nil,
				retestBy("User", member), retestBy("User", member), retestBy("User", collaborator)),
			Entry("hold if the PR author is trusted", true, member, nil, nil,
				retestBy("User", member), retestBy("User", member), retestBy("User", contributor)),
			Entry("hold if the PR is labeled ok-to-test", true, contributor, []ghgraphql.Label{{Name: "ok-to-test"}}, nil,
				retestBy("User", contributor), retestBy("User", contributor), retestBy("User", contributor)),
			Entry("hold if the last command is from an app, since Prow may trust it", true, contributor, nil, nil,
				retestBy("User", member), retestBy("User", member), retestBy("Bot", "some-app")),
			Entry("hold if Prow accepted earlier commands from users who are no longer trusted", true, contributor, nil, nil,
				at(now.Add(-time.Hour), retestBy("User", contributor)), at(now.Add(-time.Hour), retestBy("User", contributor)), at(now, retestBy("User", member))),
			Entry("hold if the lookup fails", true, contributor, nil, errors.New("lookup failed"),
				retestBy("User", contributor), retestBy("User", contributor), retestBy("User", contributor)),
		)
	})
})
