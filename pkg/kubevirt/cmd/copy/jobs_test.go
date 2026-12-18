/*
 * Copyright 2021 The KubeVirt Authors.
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *     http://www.apache.org/licenses/LICENSE-2.0
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 */

package copy

import (
	"fmt"
	"os"
	"path"
	"reflect"
	"strings"
	"testing"

	"kubevirt.io/project-infra/pkg/kubevirt/prowjobconfigs"
	"kubevirt.io/project-infra/pkg/kubevirt/release"
	"kubevirt.io/project-infra/pkg/querier"

	"sigs.k8s.io/yaml"

	"github.com/go-test/deep"
	"github.com/google/go-github/github"
	corev1 "k8s.io/api/core/v1"
	v1 "sigs.k8s.io/prow/pkg/apis/prowjobs/v1"
	"sigs.k8s.io/prow/pkg/config"
)

func Test_getSourceAndTargetRelease(t *testing.T) {
	type args struct {
		releases []*github.RepositoryRelease
	}
	tests := []struct {
		name              string
		args              args
		wantTargetRelease *querier.SemVer
		wantSourceRelease *querier.SemVer
		wantErr           error
	}{
		{
			name: "has one patch Release for latest",
			args: args{
				releases: []*github.RepositoryRelease{
					release.Release("v1.22.0"),
					release.Release("v1.21.3"),
				},
			},
			wantTargetRelease: &querier.SemVer{
				Major: "1",
				Minor: "22",
				Patch: "0",
			},
			wantSourceRelease: &querier.SemVer{
				Major: "1",
				Minor: "21",
				Patch: "3",
			},
			wantErr: nil,
		},
		{
			name: "has two patch releases for latest",
			args: args{
				releases: []*github.RepositoryRelease{
					release.Release("v1.22.1"),
					release.Release("v1.22.0"),
					release.Release("v1.21.3"),
				},
			},
			wantTargetRelease: &querier.SemVer{
				Major: "1",
				Minor: "22",
				Patch: "1",
			},
			wantSourceRelease: &querier.SemVer{
				Major: "1",
				Minor: "21",
				Patch: "3",
			},
			wantErr: nil,
		},
		{
			name: "has one Release only, should err",
			args: args{
				releases: []*github.RepositoryRelease{
					release.Release("v1.22.1"),
				},
			},
			wantTargetRelease: nil,
			wantSourceRelease: nil,
			wantErr:           fmt.Errorf("less than two releases"),
		},
		{
			name: "has two major same releases",
			args: args{
				releases: []*github.RepositoryRelease{
					release.Release("v1.22.1"),
					release.Release("v1.22.0"),
				},
			},
			wantTargetRelease: &querier.SemVer{
				Major: "1",
				Minor: "22",
				Patch: "1",
			},
			wantSourceRelease: nil,
			wantErr:           fmt.Errorf("no source Release found"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotTargetRelease, gotSourceRelease, gotErr := getSourceAndTargetRelease(tt.args.releases)
			if !reflect.DeepEqual(gotErr, tt.wantErr) {
				t.Errorf("getSourceAndTargetRelease() got = %v, want %v", gotErr, tt.wantErr)
			}
			if !reflect.DeepEqual(gotTargetRelease, tt.wantTargetRelease) {
				t.Errorf("getSourceAndTargetRelease() got = %v, want %v", gotTargetRelease, tt.wantTargetRelease)
			}
			if !reflect.DeepEqual(gotSourceRelease, tt.wantSourceRelease) {
				t.Errorf("getSourceAndTargetRelease() got1 = %v, want %v", gotSourceRelease, tt.wantSourceRelease)
			}
		})
	}
}

func Test_copyPeriodicJobsForNewProvider(t *testing.T) {
	type args struct {
		jobConfig                   *config.JobConfig
		targetProviderReleaseSemver *querier.SemVer
		sourceProviderReleaseSemver *querier.SemVer
	}
	tests := []struct {
		name                                 string
		args                                 args
		wantUpdated                          bool
		wantJobConfig                        *config.JobConfig
		wantJobStatesToReportInSerialization bool
	}{
		/*
			checks that in the case of explicitly leaving the job_states_to_report empty, which implies that we do not
			want to report in any case, this empty config is preserved in the resulting modified version that has been
			written to storage.
		*/
		// TODO it seems that job_states_to_report has gotten an omitempty which effectively removes it when serializing
		// need to see whether we can reactivate the test
		//{
		//	name: "reporterconfig with empty job states slice is preserved even with no job state to report",
		//	args: args{
		//		jobConfig: &config.JobConfig{
		//			Periodics: []config.Periodic{
		//				{
		//					JobBase: config.JobBase{
		//						Labels: map[string]string{},
		//						ReporterConfig: &v1.ReporterConfig{
		//							Slack: &v1.SlackReporterConfig{
		//								JobStatesToReport: []v1.ProwJobState{},
		//							},
		//						},
		//						Name: prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
		//						Spec: &corev1.PodSpec{
		//							Containers: []corev1.Container{
		//								{
		//									Env: []corev1.EnvVar{},
		//								},
		//							},
		//						},
		//					},
		//					Interval: "",
		//					Cron:     "0 1,9,17 * * *",
		//					Tags:     nil,
		//				},
		//			},
		//		},
		//		targetProviderReleaseSemver: semver("1", "22", "0"),
		//		sourceProviderReleaseSemver: semver("1", "21", "0"),
		//	},
		//	wantUpdated: true,
		//	wantJobConfig: &config.JobConfig{
		//		Periodics: []config.Periodic{
		//			{
		//				JobBase: config.JobBase{
		//					Labels: map[string]string{},
		//					Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
		//					ReporterConfig: &v1.ReporterConfig{
		//						Slack: &v1.SlackReporterConfig{
		//							JobStatesToReport: []v1.ProwJobState{},
		//						},
		//					},
		//					Spec: &corev1.PodSpec{
		//						Containers: []corev1.Container{
		//							{
		//								Env: []corev1.EnvVar{},
		//							},
		//						},
		//					},
		//				},
		//				Interval: "",
		//				Cron:     "0 1,9,17 * * *",
		//				Tags:     nil,
		//			},
		//			{
		//				JobBase: config.JobBase{
		//					Annotations: map[string]string{},
		//					Labels:      map[string]string{},
		//					Name:        prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network"),
		//					ReporterConfig: &v1.ReporterConfig{
		//						Slack: &v1.SlackReporterConfig{
		//							JobStatesToReport: []v1.ProwJobState{},
		//						},
		//					},
		//					Spec: &corev1.PodSpec{
		//						Containers: []corev1.Container{
		//							{
		//								Env: []corev1.EnvVar{},
		//							},
		//						},
		//					},
		//				},
		//				Interval: "",
		//				Cron:     "10 2,10,18 * * *",
		//				Tags:     nil,
		//			},
		//		},
		//	},
		//	wantJobStatesToReportInSerialization: true,
		//},
		{
			name: "extra_refs field exists for new provider job",
			args: args{
				jobConfig: &config.JobConfig{
					Periodics: []config.Periodic{
						{
							JobBase: config.JobBase{
								Labels: map[string]string{},
								Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
								Spec: &corev1.PodSpec{
									Containers: []corev1.Container{
										{
											Env: []corev1.EnvVar{},
										},
									},
								},
								UtilityConfig: config.UtilityConfig{
									ExtraRefs: []v1.Refs{
										{
											Org:     "kubevirt",
											Repo:    "kubevirt",
											BaseRef: "main",
										},
									},
								},
							},
							Interval: "",
							Cron:     "0 1,7,13,19 * * *",
							Tags:     nil,
						},
					},
				},
				targetProviderReleaseSemver: semver("1", "22", "0"),
				sourceProviderReleaseSemver: semver("1", "21", "0"),
			},
			wantUpdated: true,
			wantJobConfig: &config.JobConfig{
				Periodics: []config.Periodic{
					{
						JobBase: config.JobBase{
							Labels: map[string]string{},
							Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{},
									},
								},
							},
							UtilityConfig: config.UtilityConfig{
								ExtraRefs: []v1.Refs{
									{
										Org:     "kubevirt",
										Repo:    "kubevirt",
										BaseRef: "main",
									},
								},
							},
						},
						Interval: "",
						Cron:     "0 1,7,13,19 * * *",
						Tags:     nil,
					},
					{
						JobBase: config.JobBase{
							Annotations: map[string]string{},
							Labels:      prowjobconfigs.ApplySelectionLabels(map[string]string{}, prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network")),
							Name:        prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{},
									},
								},
							},
							UtilityConfig: config.UtilityConfig{
								ExtraRefs: []v1.Refs{
									{
										Org:     "kubevirt",
										Repo:    "kubevirt",
										BaseRef: "main",
									},
								},
							},
						},
						Interval: "",
						Cron:     "10 2,8,14,20 * * *",
						Tags:     nil,
					},
				},
			},
			wantJobStatesToReportInSerialization: false,
		},
		{
			name: "annotations and labels are copied",
			args: args{
				jobConfig: &config.JobConfig{
					Periodics: []config.Periodic{
						{
							JobBase: config.JobBase{
								Annotations: map[string]string{
									"your-annotation": "value-goes-here",
								},
								Labels: map[string]string{
									"your-label": "value-goes-here",
								},
								Name: prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
								Spec: &corev1.PodSpec{
									Containers: []corev1.Container{
										{
											Env: []corev1.EnvVar{},
										},
									},
								},
								UtilityConfig: config.UtilityConfig{
									ExtraRefs: []v1.Refs{
										{
											Org:     "kubevirt",
											Repo:    "kubevirt",
											BaseRef: "main",
										},
									},
								},
							},
							Interval: "",
							Cron:     "0 1,7,13,19 * * *",
							Tags:     nil,
						},
					},
				},
				targetProviderReleaseSemver: semver("1", "22", "0"),
				sourceProviderReleaseSemver: semver("1", "21", "0"),
			},
			wantUpdated: true,
			wantJobConfig: &config.JobConfig{
				Periodics: []config.Periodic{
					{
						JobBase: config.JobBase{
							Annotations: map[string]string{
								"your-annotation": "value-goes-here",
							},
							Labels: map[string]string{
								"your-label": "value-goes-here",
							},
							Name: prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{},
									},
								},
							},
							UtilityConfig: config.UtilityConfig{
								ExtraRefs: []v1.Refs{
									{
										Org:     "kubevirt",
										Repo:    "kubevirt",
										BaseRef: "main",
									},
								},
							},
						},
						Interval: "",
						Cron:     "0 1,7,13,19 * * *",
						Tags:     nil,
					},
					{
						JobBase: config.JobBase{
							Annotations: map[string]string{
								"your-annotation": "value-goes-here",
							},
							Labels: prowjobconfigs.ApplySelectionLabels(map[string]string{
								"your-label": "value-goes-here",
							}, prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network")),
							Name: prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{},
									},
								},
							},
							UtilityConfig: config.UtilityConfig{
								ExtraRefs: []v1.Refs{
									{
										Org:     "kubevirt",
										Repo:    "kubevirt",
										BaseRef: "main",
									},
								},
							},
						},
						Interval: "",
						Cron:     "10 2,8,14,20 * * *",
						Tags:     nil,
					},
				},
			},
			wantJobStatesToReportInSerialization: false,
		},
		{
			name: "have multiple containers, check TARGET env var",
			args: args{
				jobConfig: &config.JobConfig{
					Periodics: []config.Periodic{
						{
							JobBase: config.JobBase{
								Labels: map[string]string{},
								Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
								Spec: &corev1.PodSpec{
									Containers: []corev1.Container{
										{
											Env: []corev1.EnvVar{
												{
													Name:  "Test1",
													Value: "Blah1",
												},
											},
										},
										{
											Env: []corev1.EnvVar{
												{
													Name:  "TARGET",
													Value: "k8s-1.21-sig-network",
												},
											},
										},
									},
								},
							},
							Interval: "",
							Cron:     "0 1,7,13,19 * * *",
							Tags:     nil,
						},
					},
				},
				targetProviderReleaseSemver: semver("1", "22", "0"),
				sourceProviderReleaseSemver: semver("1", "21", "0"),
			},
			wantUpdated: true,
			wantJobConfig: &config.JobConfig{
				Periodics: []config.Periodic{
					{
						JobBase: config.JobBase{
							Labels: map[string]string{},
							Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{
											{
												Name:  "Test1",
												Value: "Blah1",
											},
										},
									},
									{
										Env: []corev1.EnvVar{
											{
												Name:  "TARGET",
												Value: "k8s-1.21-sig-network",
											},
										},
									},
								},
							},
						},
						Interval: "",
						Cron:     "0 1,7,13,19 * * *",
						Tags:     nil,
					},
					{
						JobBase: config.JobBase{
							Annotations: map[string]string{},
							Labels:      prowjobconfigs.ApplySelectionLabels(map[string]string{}, prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network")),
							Name:        prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{
											{
												Name:  "Test1",
												Value: "Blah1",
											},
										},
									},
									{
										Env: []corev1.EnvVar{
											{
												Name:  "TARGET",
												Value: "k8s-1.22-sig-network",
											},
										},
									},
								},
							},
						},
						Interval: "",
						Cron:     "10 2,8,14,20 * * *",
						Tags:     nil,
					},
				},
			},
			wantJobStatesToReportInSerialization: false,
		},
		{
			name: "target job exists, nothing to do",
			args: args{
				jobConfig: &config.JobConfig{
					Periodics: []config.Periodic{
						{
							JobBase: config.JobBase{
								Labels: map[string]string{},
								Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
								Spec: &corev1.PodSpec{
									Containers: []corev1.Container{
										{
											Env: []corev1.EnvVar{
												{
													Name:  "TARGET",
													Value: "k8s-1.21-sig-network",
												},
											},
										},
									},
								},
							},
							Interval: "",
							Cron:     "0 1,7,13,19 * * *",
							Tags:     nil,
						},
						{
							JobBase: config.JobBase{
								Annotations: map[string]string{},
								Labels:      map[string]string{},
								Name:        prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network"),
								Spec: &corev1.PodSpec{
									Containers: []corev1.Container{
										{
											Env: []corev1.EnvVar{
												{
													Name:  "TARGET",
													Value: "k8s-1.22-sig-network",
												},
											},
										},
									},
								},
							},
							Interval: "",
							Cron:     "10 2,10,18 * * *",
							Tags:     nil,
						},
					},
				},
				targetProviderReleaseSemver: semver("1", "22", "0"),
				sourceProviderReleaseSemver: semver("1", "21", "0"),
			},
			wantUpdated: false,
			wantJobConfig: &config.JobConfig{
				Periodics: []config.Periodic{
					{
						JobBase: config.JobBase{
							Labels: map[string]string{},
							Name:   prowjobconfigs.CreatePeriodicJobName(semver("1", "21", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{
											{
												Name:  "TARGET",
												Value: "k8s-1.21-sig-network",
											},
										},
									},
								},
							},
						},
						Interval: "",
						Cron:     "0 1,7,13,19 * * *",
						Tags:     nil,
					},
					{
						JobBase: config.JobBase{
							Annotations: map[string]string{},
							Labels:      map[string]string{},
							Name:        prowjobconfigs.CreatePeriodicJobName(semver("1", "22", "0"), "sig-network"),
							Spec: &corev1.PodSpec{
								Containers: []corev1.Container{
									{
										Env: []corev1.EnvVar{
											{
												Name:  "TARGET",
												Value: "k8s-1.22-sig-network",
											},
										},
									},
								},
							},
						},
						Interval: "",
						Cron:     "10 2,8,14,20 * * *",
						Tags:     nil,
					},
				},
			},
			wantJobStatesToReportInSerialization: false,
		},
	}
	temp, err := os.MkdirTemp("", "jobconfig")
	panicOn(err)
	defer func() { _ = os.RemoveAll(temp) }()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if gotUpdated := copyPeriodicJobsForNewProvider(tt.args.jobConfig, tt.args.targetProviderReleaseSemver, tt.args.sourceProviderReleaseSemver); gotUpdated != tt.wantUpdated {
				t.Errorf("copyPeriodicJobsForNewProvider() = %v, want %v", gotUpdated, tt.wantUpdated)
			}
			if tt.wantUpdated && !reflect.DeepEqual(tt.args.jobConfig, tt.wantJobConfig) {
				t.Errorf("copyPeriodicJobsForNewProvider() = %v", deep.Equal(tt.args.jobConfig, tt.wantJobConfig))
			}
			marshalledConfig, err := yaml.Marshal(&tt.args.jobConfig)
			panicOn(err)
			filePath := path.Join(temp, "periodicsConfig.yaml")
			err = os.WriteFile(filePath, marshalledConfig, os.ModePerm)
			panicOn(err)
			file, err := os.ReadFile(filePath)
			panicOn(err)
			configString := string(file)
			gotJobStatesToReportInSerialization := strings.Contains(configString, "job_states_to_report")
			if tt.wantJobStatesToReportInSerialization != gotJobStatesToReportInSerialization {
				t.Errorf("copyPeriodicJobsForNewProvider(): wantJobStatesToReportInSerialization: want %t, got %t", tt.wantJobStatesToReportInSerialization, gotJobStatesToReportInSerialization)
			}
		})
	}
}

func panicOn(err error) {
	if err != nil {
		panic(err)
	}
}

func semver(major, minor, patch string) *querier.SemVer {
	return &querier.SemVer{
		Major: major,
		Minor: minor,
		Patch: patch,
	}
}

func Test_copyPresubmitJobsForNewProvider(t *testing.T) {
	type args struct {
		jobConfig                   *config.JobConfig
		targetProviderReleaseSemver *querier.SemVer
		sourceProviderReleaseSemver *querier.SemVer
	}
	tests := []struct {
		name          string
		args          args
		wantUpdated   bool
		wantJobConfig *config.JobConfig
	}{
		{
			name: "copies SkipBranches",
			args: args{
				jobConfig: &config.JobConfig{
					PresubmitsStatic: map[string][]config.Presubmit{
						prowjobconfigs.OrgAndRepoForJobConfig: {
							createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-network", true, false, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil)),
						},
					},
				},
				targetProviderReleaseSemver: newMinorSemver("1", "42"),
				sourceProviderReleaseSemver: newMinorSemver("1", "37"),
			},
			wantUpdated: true,
			wantJobConfig: &config.JobConfig{
				PresubmitsStatic: map[string][]config.Presubmit{
					prowjobconfigs.OrgAndRepoForJobConfig: {
						createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-network", true, false, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil)),
						withSelectionLabels(createPresubmitJobForRelease(newMinorSemver("1", "42"), "sig-network", false, true, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil))),
					},
				},
			},
		},
		{
			name: "copies Branches",
			args: args{
				jobConfig: &config.JobConfig{
					PresubmitsStatic: map[string][]config.Presubmit{
						prowjobconfigs.OrgAndRepoForJobConfig: {
							createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-network", true, false, false, createJobBrancher(nil, []string{"Release-\\d+\\.\\d+"})),
						},
					},
				},
				targetProviderReleaseSemver: newMinorSemver("1", "42"),
				sourceProviderReleaseSemver: newMinorSemver("1", "37"),
			},
			wantUpdated: true,
			wantJobConfig: &config.JobConfig{
				PresubmitsStatic: map[string][]config.Presubmit{
					prowjobconfigs.OrgAndRepoForJobConfig: {
						createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-network", true, false, false, createJobBrancher(nil, []string{"Release-\\d+\\.\\d+"})),
						withSelectionLabels(createPresubmitJobForRelease(newMinorSemver("1", "42"), "sig-network", false, true, false, createJobBrancher(nil, []string{"Release-\\d+\\.\\d+"}))),
					},
				},
			},
		},
		{
			name: "target job exists already",
			args: args{
				jobConfig: &config.JobConfig{
					PresubmitsStatic: map[string][]config.Presubmit{
						prowjobconfigs.OrgAndRepoForJobConfig: {
							createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-network", true, false, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil)),
							createPresubmitJobForRelease(newMinorSemver("1", "42"), "sig-network", false, true, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil)),
						},
					},
				},
				targetProviderReleaseSemver: newMinorSemver("1", "42"),
				sourceProviderReleaseSemver: newMinorSemver("1", "37"),
			},
			wantUpdated: false,
			wantJobConfig: &config.JobConfig{
				PresubmitsStatic: map[string][]config.Presubmit{
					prowjobconfigs.OrgAndRepoForJobConfig: {
						createPresubmitJobForRelease(newMinorSemver("1", "37"), "sig-network", true, false, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil)),
						createPresubmitJobForRelease(newMinorSemver("1", "42"), "sig-network", false, true, false, createJobBrancher([]string{"Release-\\d+\\.\\d+"}, nil)),
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if gotUpdated := copyPresubmitJobsForNewProvider(tt.args.jobConfig, tt.args.targetProviderReleaseSemver, tt.args.sourceProviderReleaseSemver); gotUpdated != tt.wantUpdated {
				t.Errorf("copyPresubmitJobsForNewProvider() = %v, want %v", gotUpdated, tt.wantUpdated)
			}
			if !reflect.DeepEqual(tt.args.jobConfig, tt.wantJobConfig) {
				t.Errorf("copyPresubmitJobsForNewProvider(), diff: %v",
					deep.Equal(tt.args.jobConfig, tt.wantJobConfig))
			}
		})
	}
}

func newMinorSemver(major, minor string) *querier.SemVer {
	return &querier.SemVer{
		Major: major,
		Minor: minor,
		Patch: "0",
	}
}

func TestCopiedJobsGetSelectionLabelsForNewK8sVersion(t *testing.T) {
	sourceVersion := newMinorSemver("1", "37")
	targetVersion := newMinorSemver("1", "42")

	source := createPresubmitJobForRelease(sourceVersion, "sig-network", true, false, false, createJobBrancher(nil, nil))
	source.Labels = prowjobconfigs.ApplySelectionLabels(source.Labels, source.Name)
	presubmits := &config.JobConfig{
		PresubmitsStatic: map[string][]config.Presubmit{
			prowjobconfigs.OrgAndRepoForJobConfig: {source},
		},
	}
	if !copyPresubmitJobsForNewProvider(presubmits, targetVersion, sourceVersion) {
		t.Fatal("expected a presubmit to be copied")
	}
	targetPresubmit := prowjobconfigs.CreatePresubmitJobName(targetVersion, "sig-network")
	assertSelectionLabels(t, targetPresubmit, findPresubmit(t, presubmits, targetPresubmit).Labels)
	if got := source.Labels[prowjobconfigs.LabelK8sVersion]; got != "1.37" {
		t.Fatalf("source presubmit k8s version label = %q, want 1.37", got)
	}

	sourcePeriodicName := prowjobconfigs.CreatePeriodicJobName(sourceVersion, "sig-compute")
	periodics := &config.JobConfig{
		Periodics: []config.Periodic{{
			JobBase: config.JobBase{
				Name: sourcePeriodicName,
				Labels: prowjobconfigs.ApplySelectionLabels(map[string]string{
					"preset-shared-images": "true",
				}, sourcePeriodicName),
				Spec: &corev1.PodSpec{
					Containers: []corev1.Container{{
						Env: []corev1.EnvVar{{Name: "TARGET", Value: "k8s-1.37-sig-compute"}},
					}},
				},
			},
			Cron: "0 1,7,13,19 * * *",
		}},
	}
	if !copyPeriodicJobsForNewProvider(periodics, targetVersion, sourceVersion) {
		t.Fatal("expected a periodic to be copied")
	}
	targetPeriodic := prowjobconfigs.CreatePeriodicJobName(targetVersion, "sig-compute")
	assertSelectionLabels(t, targetPeriodic, findPeriodic(t, periodics, targetPeriodic).Labels)
	if got := periodics.Periodics[0].Labels[prowjobconfigs.LabelK8sVersion]; got != "1.37" {
		t.Fatalf("source periodic k8s version label = %q, want 1.37", got)
	}
}

func assertSelectionLabels(t *testing.T, jobName string, labels map[string]string) {
	t.Helper()
	if errs := prowjobconfigs.SelectionLabelErrors(jobName, labels); len(errs) > 0 {
		t.Fatalf("selection labels: %v", errs)
	}
	if labels["preset-docker-mirror-proxy"] != "true" && labels["preset-shared-images"] != "true" {
		t.Fatalf("job %q lost its preset labels: %v", jobName, labels)
	}
}

func findPresubmit(t *testing.T, jobConfig *config.JobConfig, name string) config.Presubmit {
	t.Helper()
	for _, job := range jobConfig.PresubmitsStatic[prowjobconfigs.OrgAndRepoForJobConfig] {
		if job.Name == name {
			return job
		}
	}
	t.Fatalf("presubmit %q not found", name)
	return config.Presubmit{}
}

func findPeriodic(t *testing.T, jobConfig *config.JobConfig, name string) config.Periodic {
	t.Helper()
	for _, job := range jobConfig.Periodics {
		if job.Name == name {
			return job
		}
	}
	t.Fatalf("periodic %q not found", name)
	return config.Periodic{}
}

func withSelectionLabels(job config.Presubmit) config.Presubmit {
	job.Labels = prowjobconfigs.ApplySelectionLabels(job.Labels, job.Name)
	return job
}

func createPresubmitJobForRelease(semver *querier.SemVer, sigName string, alwaysRun, optional, skipReport bool, brancher config.Brancher) config.Presubmit {
	res := config.Presubmit{
		AlwaysRun: alwaysRun,
		Optional:  optional,
		JobBase: config.JobBase{
			Annotations: map[string]string{
				"fork-per-Release":    "true",
				"testgrid-dashboards": "kubevirt-presubmits",
			},
			Labels: map[string]string{
				"preset-docker-mirror-proxy": "true",
				"preset-shared-images":       "true",
			},
			Name: prowjobconfigs.CreatePresubmitJobName(semver, sigName),
			Spec: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Env: []corev1.EnvVar{
							{
								Name:  "WHATEVER",
								Value: "should stay unchanged",
							},
							{
								Name:  "TARGET",
								Value: prowjobconfigs.CreatePresubmitTargetValue(semver, sigName),
							},
						},
					},
				},
			},
		},
		Reporter: config.Reporter{
			SkipReport: skipReport,
		},
		Brancher: brancher,
	}
	return res
}

func createJobBrancher(skipBranches []string, branches []string) config.Brancher {
	return config.Brancher{
		SkipBranches: skipBranches,
		Branches:     branches,
	}
}
