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
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// VerifyCommand returns the cobra command for the verify subcommand.
func VerifyCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Verify that the committed phased lane overview page is up to date",
		RunE:  runVerify,
	}
}

func runVerify(cmd *cobra.Command, args []string) error {
	doc, err := loadLaneDoc(inputFile, repoName)
	if err != nil {
		return err
	}
	rendered, err := renderDoc(doc, outputFile)
	if err != nil {
		return err
	}
	existing, err := os.ReadFile(outputFile)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s does not exist; generate it with: make update-phased-lanes-doc", outputFile)
		}
		return fmt.Errorf("reading %q: %w", outputFile, err)
	}
	if bytes.Equal(existing, rendered) {
		fmt.Fprintf(cmd.OutOrStdout(), "%s is up to date\n", outputFile)
		return nil
	}
	for _, diffLine := range lineDiff(existing, rendered, 40) {
		fmt.Fprintln(cmd.OutOrStderr(), diffLine)
	}
	return fmt.Errorf("%s is out of date with %s; regenerate it with: make update-phased-lanes-doc",
		outputFile, inputFile)
}

// lineDiff returns at most maxLines lines of a simple line-based diff between
// old and new content: common leading and trailing lines are skipped, the
// changed region is reported with '-' and '+' markers.
func lineDiff(oldContent, newContent []byte, maxLines int) []string {
	oldLines := splitLines(oldContent)
	newLines := splitLines(newContent)

	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}

	var out []string
	if prefix > 0 {
		out = append(out, fmt.Sprintf("  ... %d unchanged leading lines ...", prefix))
	}
	for _, ln := range oldLines[prefix : len(oldLines)-suffix] {
		out = append(out, "- "+ln)
	}
	for _, ln := range newLines[prefix : len(newLines)-suffix] {
		out = append(out, "+ "+ln)
	}
	if suffix > 0 {
		out = append(out, fmt.Sprintf("  ... %d unchanged trailing lines ...", suffix))
	}
	if len(out) > maxLines {
		out = append(out[:maxLines], fmt.Sprintf("  ... %d more diff lines suppressed ...", len(out)-maxLines))
	}
	return out
}

// splitLines splits content into lines, dropping the empty trailing element
// that stems from a final newline.
func splitLines(content []byte) []string {
	lines := strings.Split(string(content), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
