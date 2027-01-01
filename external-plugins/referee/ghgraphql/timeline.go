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

package ghgraphql

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shurcooL/githubv4"
	"github.com/sirupsen/logrus"
	"sigs.k8s.io/prow/pkg/github"
)

var (
	cmdHoldRegex   = regexp.MustCompile(`(?mi)^/hold(\s.*)?$`)
	cmdUnholdRegex = regexp.MustCompile(`(?mi)^/(remove-hold|hold\s+cancel|unhold)\s*$`)

	// prowRefusalRegex matches both replies that Prow's trigger plugin gives to a test command it refuses, and
	// captures the URL of the refused comment. It is anchored to the start, so that a refusal text that Prow repeats
	// from a user's comment doesn't match.
	// See handleGenericComment in https://github.com/kubernetes-sigs/prow/blob/main/pkg/plugins/trigger/generic-comment.go
	prowRefusalRegex = regexp.MustCompile("\\A@\\S+: (?:PRs from untrusted users cannot be marked as trusted with|Cannot trigger testing until a trusted user reviews the PR and leaves an) `/ok-to-test`[^\n]*\n\n<details>\n\nIn response to \\[this\\]\\(([^)\\s]+)\\):")
)

// prowAppLogin is the login of the GitHub App that Prow uses, which differs from the account that referee uses.
const prowAppLogin = "kubevirt-prow"

func (g gitHubGraphQLClient) FetchPRTimeLineForLastCommit(org string, repo string, prNumber int) (PRTimelineForLastCommit, error) {
	timelineItems, err := g.fetchTimelineItemsFromPR(org, repo, prNumber)
	if err != nil {
		return PRTimelineForLastCommit{}, err
	}
	return fetchPRTimeLineItemsFromGraphQuery(timelineItems), nil
}

func (g gitHubGraphQLClient) fetchTimelineItemsFromPR(org string, repo string, prNumber int) (TimelineItems, error) {
	var query struct {
		Repository struct {
			PullRequest struct {
				TimelineItems TimelineItems `graphql:"timelineItems(first:100, itemTypes:[PULL_REQUEST_COMMIT, BASE_REF_FORCE_PUSHED_EVENT, HEAD_REF_FORCE_PUSHED_EVENT, ISSUE_COMMENT])"`
			} `graphql:"pullRequest(number: $prNumber)"`
		} `graphql:"repository(owner: $org, name: $repo)"`
	}
	variables := map[string]interface{}{
		"prNumber": githubv4.Int(prNumber),
		"org":      githubv4.String(org),
		"repo":     githubv4.String(repo),
	}

	err := g.gitHubClient.Query(context.Background(), &query, variables)
	if err != nil {
		return TimelineItems{}, fmt.Errorf("failed to use github query %+v with variables %v: %w", query, variables, err)
	}
	return query.Repository.PullRequest.TimelineItems, nil
}

func fetchPRTimeLineItemsFromGraphQuery(timelineItems TimelineItems) PRTimelineForLastCommit {
	const phase2Intro = "Required labels detected, running phase 2 presubmits:"

	lastPush := determineLastPush(timelineItems)
	refusedCommentURLs := determineRefusedCommentURLs(timelineItems)

	result := PRTimelineForLastCommit{}
	for _, timelineItem := range timelineItems.Nodes {
		if strings.Contains(timelineItem.BodyText, phase2Intro) {
			continue
		}
		switch {
		case isRetestCommentAfterLastPush(timelineItem, lastPush):
			if refusedCommentURLs[timelineItem.URL] {
				continue
			}
			result.NumberOfRetestComments += 1
			result.PRTimeLineItems = append(result.PRTimeLineItems, PRTimeLineItem{ItemType: RetestComment, Item: timelineItem})
		case isHoldCommentAfterLastPush(timelineItem, lastPush):
			result.WasHeld = true
			result.PRTimeLineItems = append(result.PRTimeLineItems, PRTimeLineItem{ItemType: HoldComment, Item: timelineItem})
		case isUnholdCommentAfterLastPush(timelineItem, lastPush):
			result.WasHoldCanceled = true
			result.PRTimeLineItems = append(result.PRTimeLineItems, PRTimeLineItem{ItemType: UnholdComment, Item: timelineItem})
		}
	}
	return result
}

// determineRefusedCommentURLs returns the URLs of the comments with test commands that Prow refused to run.
func determineRefusedCommentURLs(timelineItems TimelineItems) map[string]bool {
	refused := map[string]bool{}
	for _, timelineItem := range timelineItems.Nodes {
		author := timelineItem.IssueCommentFragment.Author
		// a user account may have the same login as the app
		if author.Typename != github.UserTypeBot || author.Login != prowAppLogin {
			continue
		}
		if match := prowRefusalRegex.FindStringSubmatch(timelineItem.Body); match != nil {
			refused[match[1]] = true
		}
	}
	return refused
}

func determineLastPush(timelineItems TimelineItems) time.Time {
	lastPush := time.Time{}

	var itemDate time.Time
	for _, timelineItem := range timelineItems.Nodes {
		if isCommit(timelineItem) {
			itemDate = timelineItem.PullRequestCommitFragment.Commit.CommittedDate
			logrus.Debugf("commit found: %+v", timelineItem.PullRequestCommitFragment)
		} else if isHeadRefForcePush(timelineItem) {
			itemDate = timelineItem.HeadRefForcePushFragment.CreatedAt
			logrus.Debugf("head ref force push found: %+v", timelineItem.HeadRefForcePushFragment)
		} else if isBaseRefForcePush(timelineItem) {
			itemDate = timelineItem.BaseRefForcePushFragment.CreatedAt
			logrus.Debugf("base ref force push found: %+v", timelineItem.BaseRefForcePushFragment)
		}
		if itemDate.After(lastPush) {
			logrus.Debugf("updating last push: %+v", lastPush)
			lastPush = itemDate
		}
	}
	return lastPush
}

func isCommit(timelineItem TimelineItem) bool {
	return timelineItem.PullRequestCommitFragment != PullRequestCommitFragment{}
}

func isHeadRefForcePush(timelineItem TimelineItem) bool {
	return timelineItem.HeadRefForcePushFragment.Actor.Login != ""
}

func isBaseRefForcePush(timelineItem TimelineItem) bool {
	return timelineItem.BaseRefForcePushFragment.Actor.Login != ""

}

func isRetestCommentAfterLastPush(timelineItem TimelineItem, lastPush time.Time) bool {
	return isIssueCommentAfterLastPush(timelineItem, lastPush) &&
		(strings.HasPrefix(timelineItem.IssueCommentFragment.BodyText, "/retest") ||
			strings.HasPrefix(timelineItem.IssueCommentFragment.BodyText, "/test"))
}

func isHoldCommentAfterLastPush(timelineItem TimelineItem, lastPush time.Time) bool {
	return isIssueCommentAfterLastPush(timelineItem, lastPush) &&
		cmdHoldRegex.MatchString(timelineItem.IssueCommentFragment.BodyText)
}

func isUnholdCommentAfterLastPush(timelineItem TimelineItem, lastPush time.Time) bool {
	return isIssueCommentAfterLastPush(timelineItem, lastPush) &&
		cmdUnholdRegex.MatchString(timelineItem.IssueCommentFragment.BodyText)
}

func isIssueCommentAfterLastPush(timelineItem TimelineItem, lastPush time.Time) bool {
	return timelineItem.IssueCommentFragment != IssueCommentFragment{} &&
		timelineItem.IssueCommentFragment.CreatedAt.After(lastPush)
}
