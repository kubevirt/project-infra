package main

import (
	"strings"
	"testing"

	"kubevirt.io/project-infra/pkg/kubevirtci"
	"kubevirt.io/project-infra/pkg/querier"
	"sigs.k8s.io/prow/pkg/config"
)

func TestDeletePresubmitJobForReleaseMarshalRoundTrip(t *testing.T) {
	jobConfig := &config.JobConfig{
		PresubmitsStatic: map[string][]config.Presubmit{
			OrgAndRepoForJobConfig: {
				{
					JobBase: config.JobBase{
						Name: createKubevirtciPresubmitJobName(&querier.SemVer{Major: "1", Minor: "34", Patch: "0"}),
						Spec: v1PodSpecPtrWithEmptyContainerName(),
					},
				},
				{
					JobBase: config.JobBase{
						Name: "keep-me",
						Spec: v1PodSpecPtrWithEmptyContainerName(),
					},
				},
			},
		},
	}

	updated := deletePresubmitJobForRelease(jobConfig, &querier.SemVer{Major: "1", Minor: "34", Patch: "0"})
	if !updated {
		t.Fatalf("expected updated")
	}
	out, err := kubevirtci.MarshalJobConfig(jobConfig)
	if err != nil {
		t.Fatalf("MarshalJobConfig() error = %v", err)
	}
	if strings.Contains(string(out), "check-provision-k8s-1.34") {
		t.Fatalf("expected removed job to be absent, got:\n%s", string(out))
	}
	if strings.Contains(string(out), "name: \"\"") {
		t.Fatalf("expected no empty container names, got:\n%s", string(out))
	}
}
