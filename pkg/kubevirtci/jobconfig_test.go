/*
Copyright 2026 The KubeVirt Authors.
Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at
    http://www.apache.org/licenses/LICENSE-2.0
Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package kubevirtci

import (
	"os"
	"strings"
	"testing"
	"time"

	v1 "k8s.io/api/core/v1"
	prowjobs "sigs.k8s.io/prow/pkg/apis/prowjobs/v1"
	"sigs.k8s.io/prow/pkg/config"
)

const testOrgAndRepo = "kubevirt/kubevirtci"

func TestMarshalJobConfigOmitsEmptyFields(t *testing.T) {
	jobConfig := &config.JobConfig{
		PresubmitsStatic: map[string][]config.Presubmit{
			testOrgAndRepo: {
				{
					JobBase: config.JobBase{
						Name: "test-job",
						Spec: podSpecWithEmptyContainerName(),
						UtilityConfig: config.UtilityConfig{
							DecorationConfig: &prowjobs.DecorationConfig{
								Timeout: &prowjobs.Duration{Duration: 3 * time.Hour},
							},
						},
					},
				},
			},
		},
	}

	out, err := MarshalJobConfig(jobConfig)
	if err != nil {
		t.Fatalf("MarshalJobConfig() error = %v", err)
	}
	output := string(out)

	if strings.Contains(output, "name: \"\"") {
		t.Fatalf("expected no empty container names, got:\n%s", output)
	}
	if strings.Contains(output, "resources: {}") {
		t.Fatalf("expected no empty resources, got:\n%s", output)
	}
	if !strings.Contains(output, "image: quay.io/test/image:v1") {
		t.Fatalf("expected container image to be present, got:\n%s", output)
	}
	if strings.Contains(output, "Duration:") {
		t.Fatalf("expected Duration to be marshaled as a duration string, got:\n%s", output)
	}
	if !strings.Contains(output, "timeout: 3h0m0s") {
		t.Fatalf("expected decoration timeout to be present, got:\n%s", output)
	}

	reloaded := reloadJobConfig(t, out)
	presubmits := reloaded.PresubmitsStatic[testOrgAndRepo]
	if len(presubmits) != 1 {
		t.Fatalf("expected 1 presubmit, got %d", len(presubmits))
	}
	if presubmits[0].Name != "test-job" {
		t.Fatalf("expected job name test-job, got %q", presubmits[0].Name)
	}
	if presubmits[0].Spec == nil || len(presubmits[0].Spec.Containers) != 1 {
		t.Fatalf("expected job spec with 1 container, got: %#v", presubmits[0].Spec)
	}
	if len(presubmits[0].Spec.InitContainers) != 1 {
		t.Fatalf("expected job spec with 1 init container, got: %#v", presubmits[0].Spec)
	}
	if presubmits[0].DecorationConfig == nil || presubmits[0].DecorationConfig.Timeout == nil || presubmits[0].DecorationConfig.Timeout.Duration != 3*time.Hour {
		t.Fatalf("expected decoration timeout 3h, got: %#v", presubmits[0].DecorationConfig)
	}
}

func TestMarshalJobConfigOmitsEmptyResourceRequests(t *testing.T) {
	jobConfig := &config.JobConfig{
		PresubmitsStatic: map[string][]config.Presubmit{
			testOrgAndRepo: {
				{
					JobBase: config.JobBase{
						Name: "test-job",
						Spec: podSpecWithEmptyResourceRequests(),
					},
				},
			},
		},
	}

	out, err := MarshalJobConfig(jobConfig)
	if err != nil {
		t.Fatalf("MarshalJobConfig() error = %v", err)
	}
	if strings.Contains(string(out), "resources: {}") {
		t.Fatalf("expected no empty resources for empty requests, got:\n%s", string(out))
	}
	if strings.Contains(string(out), "requests: {}") {
		t.Fatalf("expected no empty requests, got:\n%s", string(out))
	}
}

func reloadJobConfig(t *testing.T, content []byte) config.JobConfig {
	t.Helper()

	tmpFile, err := os.CreateTemp("", "job-config-*.yaml")
	if err != nil {
		t.Fatalf("CreateTemp() error = %v", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()
	if _, err := tmpFile.Write(content); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := tmpFile.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reloaded, err := config.ReadJobConfig(tmpFile.Name())
	if err != nil {
		t.Fatalf("ReadJobConfig() error = %v, got:\n%s", err, string(content))
	}
	return reloaded
}

func podSpecWithEmptyContainerName() *v1.PodSpec {
	return &v1.PodSpec{
		Containers: []v1.Container{
			{
				Image: "quay.io/test/image:v1",
			},
		},
		InitContainers: []v1.Container{
			{
				Image: "quay.io/test/init-image:v1",
			},
		},
	}
}

func podSpecWithEmptyResourceRequests() *v1.PodSpec {
	return &v1.PodSpec{
		Containers: []v1.Container{
			{
				Image: "quay.io/test/image:v1",
				Resources: v1.ResourceRequirements{
					Requests: v1.ResourceList{},
				},
			},
		},
	}
}
