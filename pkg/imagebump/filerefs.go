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

package imagebump

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/sirupsen/logrus"
)

// kubevirtCIRefToken matches one quay.io/kubevirtci reference through the end of its
// tag or digest token. A suffix such as -debug is part of that token, so an
// unsupported pin is left unchanged instead of keeping the suffix after a new tag.
// A shell quote or brace after a complete pin is not part of the token.
var kubevirtCIRefToken = regexp.MustCompile(`quay\.io/kubevirtci/[a-z0-9][a-z0-9.-]*(?::[A-Za-z0-9][A-Za-z0-9._-]*|@sha256:[A-Za-z0-9][A-Za-z0-9._-]*)`)

// supportedTag is the date-and-hash tag published by project-infra. A longer token
// such as v20260708-fc5fb56-debug does not match and is left unchanged.
var supportedTag = regexp.MustCompile(`^v?[0-9]+-[a-z0-9]{7,9}$`)

var supportedDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// BumpKubevirtCIRefs replaces each pinned quay.io/kubevirtci image in content
// with latest's tag for that image. Images with no matching tag, references
// whose tag is not a complete published pin, and tag@digest references are
// left as they are.
func BumpKubevirtCIRefs(content string, latest func(imageRef string) (string, error)) (string, error) {
	locs := kubevirtCIRefToken.FindAllStringIndex(content, -1)
	if len(locs) == 0 {
		return content, nil
	}
	tags := map[string]string{}
	for _, loc := range locs {
		// tag@sha256:<hex> resolves by digest. Replacing only the tag would
		// leave the old digest in place, so the image would not change.
		if tagFollowedByDigest(content, loc[1]) {
			continue
		}
		imageRef, ok := supportedImageRef(content[loc[0]:loc[1]])
		if !ok {
			continue
		}
		if _, seen := tags[imageRef]; seen {
			continue
		}
		tag, err := latest(imageRef)
		if err != nil {
			if errors.Is(err, ErrNoMatchingTag) {
				logrus.WithError(err).Warn("skipping image bump for repository with no matching tags")
				tags[imageRef] = ""
				continue
			}
			return "", fmt.Errorf("%s: %w", imageRef, err)
		}
		tags[imageRef] = tag
	}
	updated := content
	for i := len(locs) - 1; i >= 0; i-- {
		loc := locs[i]
		if tagFollowedByDigest(updated, loc[1]) {
			continue
		}
		imageRef, ok := supportedImageRef(updated[loc[0]:loc[1]])
		if !ok {
			continue
		}
		tag := tags[imageRef]
		if tag == "" {
			continue
		}
		updated = updated[:loc[0]] + imageRef + ":" + tag + updated[loc[1]:]
	}
	return updated, nil
}

func tagFollowedByDigest(content string, end int) bool {
	return end < len(content) && content[end] == '@'
}

func supportedImageRef(pinned string) (string, bool) {
	if repo, digest, ok := strings.Cut(pinned, "@"); ok {
		if !supportedDigest.MatchString(digest) {
			return "", false
		}
		return repo, true
	}
	repo, tag, ok := SplitImageRef(pinned)
	if !ok || !supportedTag.MatchString(tag) {
		return "", false
	}
	return repo, true
}

// BumpKubevirtCIRefsInFile updates quay.io/kubevirtci image pins in path.
func BumpKubevirtCIRefsInFile(path string) error {
	if err := requireSkopeo(); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	next, err := BumpKubevirtCIRefs(string(data), LatestSkopeoTag)
	if err != nil {
		return err
	}
	if next == string(data) {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(next), info.Mode()&os.ModePerm)
}
