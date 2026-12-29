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

package main

import (
	"reflect"
	"testing"

	"sigs.k8s.io/prow/pkg/config"
)

func TestPeriodicJobNamesFromJobConfig(t *testing.T) {
	tests := []struct {
		name      string
		jobConfig *config.JobConfig
		want      jobNames
	}{
		{
			name:      "no periodics",
			jobConfig: &config.JobConfig{},
			want:      jobNames{},
		},
		{
			name: "returns matching periodics and skips other jobs",
			jobConfig: &config.JobConfig{
				Periodics: []config.Periodic{
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-sig-compute"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-sig-compute-migrations"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.35-sig-operator"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-ipv6-sig-network"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-sig-operator-root"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-sig-network-with-dnc"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-sig-performance-kwok"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-s390x"}},
					{JobBase: config.JobBase{Name: "periodic-kubevirt-e2e-k8s-1.37-vsock-local"}},
					{JobBase: config.JobBase{Name: "pull-kubevirt-e2e-k8s-1.37-sig-compute"}},
				},
			},
			want: jobNames{
				"periodic-kubevirt-e2e-k8s-1.37-sig-compute",
				"periodic-kubevirt-e2e-k8s-1.37-sig-compute-migrations",
				"periodic-kubevirt-e2e-k8s-1.35-sig-operator",
				"periodic-kubevirt-e2e-k8s-1.37-ipv6-sig-network",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := periodicJobNamesFromJobConfig(tt.jobConfig); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("periodicJobNamesFromJobConfig() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestJobNamesSet(t *testing.T) {
	var names jobNames
	for _, name := range []string{"periodic-kubevirt-e2e-k8s-1.37-sig-compute", "periodic-kubevirt-e2e-k8s-1.37-sig-network"} {
		if err := names.Set(name); err != nil {
			t.Fatalf("jobNames.Set(%q) failed: %v", name, err)
		}
	}
	want := "periodic-kubevirt-e2e-k8s-1.37-sig-compute,periodic-kubevirt-e2e-k8s-1.37-sig-network"
	if got := names.String(); got != want {
		t.Errorf("jobNames.String() = %q, want %q", got, want)
	}
}
