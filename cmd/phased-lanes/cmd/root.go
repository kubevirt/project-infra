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

package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Flag defaults; also used by the tests so the CLI defaults and the test
// expectations cannot drift apart.
const (
	defaultInputFile  = "github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-presubmits.yaml"
	defaultRepo       = "kubevirt/kubevirt"
	defaultOutputFile = "docs/phased-lanes.md"
)

var (
	rootCmd = &cobra.Command{
		Use:   "phased-lanes",
		Short: "phased-lanes visualizes the order in which the phased plugin handles presubmit lanes",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprint(cmd.OutOrStderr(), cmd.UsageString())
		},
	}
	inputFile  string
	repoName   string
	outputFile string
)

func init() {
	rootCmd.PersistentFlags().StringVar(&inputFile, "input", defaultInputFile,
		"Input Prow presubmits YAML file path")
	rootCmd.PersistentFlags().StringVar(&repoName, "repo", defaultRepo,
		"Org/repo key of the presubmits to visualize")
	rootCmd.PersistentFlags().StringVar(&outputFile, "output", defaultOutputFile,
		"Output Markdown file path")
	rootCmd.AddCommand(UpdateCommand())
	rootCmd.AddCommand(VerifyCommand())
}

// Execute runs the phased-lanes CLI.
func Execute() error {
	return rootCmd.Execute()
}
