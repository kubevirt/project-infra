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

// kubevirtCIPinnedRef matches a quay.io/kubevirtci image pin and nothing after it,
// so a tag in the middle of a shell line is replaced without eating the rest of the line.
var kubevirtCIPinnedRef = regexp.MustCompile(`quay\.io/kubevirtci/[a-z0-9][a-z0-9.-]*(?::v?[0-9]+-[a-z0-9]{7,9}|@sha256:[a-f0-9]{64})`)

// BumpKubevirtCIRefs replaces each pinned quay.io/kubevirtci image in content
// with latest's tag for that image. Images with no matching tag are left as they are.
func BumpKubevirtCIRefs(content string, latest func(imageRef string) (string, error)) (string, error) {
	matches := kubevirtCIPinnedRef.FindAllString(content, -1)
	if len(matches) == 0 {
		return content, nil
	}
	tags := map[string]string{}
	for _, pinned := range matches {
		imageRef := imageRepoFromPinned(pinned)
		if imageRef == "" {
			continue
		}
		if _, ok := tags[imageRef]; ok {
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
	for imageRef, tag := range tags {
		if tag == "" {
			continue
		}
		re := regexp.MustCompile(regexp.QuoteMeta(imageRef) + `(?::v?[0-9]+-[a-z0-9]{7,9}|@sha256:[a-f0-9]{64})`)
		updated = re.ReplaceAllString(updated, imageRef+":"+tag)
	}
	return updated, nil
}

func imageRepoFromPinned(pinned string) string {
	if repo, _, ok := strings.Cut(pinned, "@sha256:"); ok {
		return repo
	}
	repo, _, ok := SplitImageRef(pinned)
	if !ok {
		return ""
	}
	return repo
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
