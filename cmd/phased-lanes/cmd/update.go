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
	"os"

	"github.com/spf13/cobra"
)

// UpdateCommand returns the cobra command for the update subcommand.
func UpdateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Render the phased lane overview Markdown page and write it to disk",
		RunE:  runUpdate,
	}
}

func runUpdate(cmd *cobra.Command, args []string) error {
	doc, err := loadLaneDoc(inputFile, repoName)
	if err != nil {
		return err
	}
	content, err := renderDoc(doc, outputFile)
	if err != nil {
		return err
	}
	if err := os.WriteFile(outputFile, content, 0644); err != nil {
		return fmt.Errorf("writing %q: %w", outputFile, err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", outputFile)
	return nil
}
