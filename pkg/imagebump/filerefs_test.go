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
	"strings"
	"testing"
)

func TestBumpKubevirtCIRefs_shellLineKeepsSurroundingText(t *testing.T) {
	const input = `GINKGO_TESTS_IMAGE="${GINKGO_TESTS_IMAGE-quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56}"
`
	got, err := BumpKubevirtCIRefs(input, func(imageRef string) (string, error) {
		if imageRef != "quay.io/kubevirtci/ginkgo-tests" {
			t.Fatalf("image = %s", imageRef)
		}
		return "v202611280053-b80cedc", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `GINKGO_TESTS_IMAGE="${GINKGO_TESTS_IMAGE-quay.io/kubevirtci/ginkgo-tests:v202611280053-b80cedc}"
`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestBumpKubevirtCIRefs_digestAndUnrelatedText(t *testing.T) {
	const input = `image: quay.io/kubevirtci/golang@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
keep quay.io/other/golang:v1
`
	got, err := BumpKubevirtCIRefs(input, func(imageRef string) (string, error) {
		if imageRef != "quay.io/kubevirtci/golang" {
			t.Fatalf("image = %s", imageRef)
		}
		return "v202611280053-b80cedc", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "quay.io/kubevirtci/golang:v202611280053-b80cedc\n") {
		t.Fatalf("digest was not replaced: %q", got)
	}
	if !strings.Contains(got, "keep quay.io/other/golang:v1\n") {
		t.Fatalf("unrelated image changed: %q", got)
	}
}

func TestBumpKubevirtCIRefs_extendedTagIsLeftAlone(t *testing.T) {
	const input = `quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56-debug
quay.io/kubevirtci/golang:v20260708-fc5fb56"
`
	got, err := BumpKubevirtCIRefs(input, func(imageRef string) (string, error) {
		if imageRef != "quay.io/kubevirtci/golang" {
			t.Fatalf("image = %s", imageRef)
		}
		return "v202611280053-b80cedc", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56-debug
quay.io/kubevirtci/golang:v202611280053-b80cedc"
`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestBumpKubevirtCIRefs_digestSuffixIsLeftAlone(t *testing.T) {
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	input := "quay.io/kubevirtci/golang@sha256:" + digest + "-debug\n" +
		"quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56\n"
	got, err := BumpKubevirtCIRefs(input, func(imageRef string) (string, error) {
		if imageRef != "quay.io/kubevirtci/ginkgo-tests" {
			t.Fatalf("image = %s", imageRef)
		}
		return "v202611280053-b80cedc", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "quay.io/kubevirtci/golang@sha256:" + digest + "-debug\n" +
		"quay.io/kubevirtci/ginkgo-tests:v202611280053-b80cedc\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestBumpKubevirtCIRefs_tagAndDigestIsLeftAlone(t *testing.T) {
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	input := "quay.io/kubevirtci/golang:v20260708-fc5fb56@sha256:" + digest + "\n" +
		"quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56\"\n"
	got, err := BumpKubevirtCIRefs(input, func(imageRef string) (string, error) {
		if imageRef != "quay.io/kubevirtci/ginkgo-tests" {
			t.Fatalf("image = %s", imageRef)
		}
		return "v202611280053-b80cedc", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "quay.io/kubevirtci/golang:v20260708-fc5fb56@sha256:" + digest + "\n" +
		"quay.io/kubevirtci/ginkgo-tests:v202611280053-b80cedc\"\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestBumpKubevirtCIRefs_noMatchingTagLeavesPin(t *testing.T) {
	const input = `quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56`
	got, err := BumpKubevirtCIRefs(input, func(string) (string, error) {
		return "", ErrNoMatchingTag
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != input {
		t.Fatalf("got %q", got)
	}
}

func TestBumpKubevirtCIRefs_latestError(t *testing.T) {
	_, err := BumpKubevirtCIRefs(`quay.io/kubevirtci/ginkgo-tests:v20260708-fc5fb56`, func(string) (string, error) {
		return "", errors.New("registry down")
	})
	if err == nil || !strings.Contains(err.Error(), "registry down") {
		t.Fatalf("got %v", err)
	}
}
