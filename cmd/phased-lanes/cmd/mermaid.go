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
	"path"
	"strings"

	"sigs.k8s.io/prow/pkg/config"
)

// Node identifiers are generated and index-based so lane names never leak
// into Mermaid identifiers.
const (
	prNodeID      = "pr_opened"
	reviewNodeID  = "review_labels"
	manualNodeID  = "manual_required"
	flowchartKind = "flowchart TD"
	// subgraphDirection stacks a lane group's nodes vertically. Without it
	// the subgraphs inherit the graph direction and spread their lanes
	// horizontally, which makes the chart unreadably wide.
	subgraphDirection = "direction TB"
)

func phaseNodeID(index int) string {
	return fmt.Sprintf("phase_%d", index)
}

func phaseLaneNodeID(index, lane int) string {
	return fmt.Sprintf("p%d_%d", index, lane)
}

func manualLaneNodeID(lane int) string {
	return fmt.Sprintf("m_%d", lane)
}

// renderMermaid renders the lane-order flowchart (without the surrounding
// code fence) and validates its structure before returning it. Lane groups
// are subgraphs whose nodes stack vertically, so the chart stays narrow and
// renders at natural size in the GitHub preview; lane names drop the repo's
// pull-<repo>- prefix, the tables in the page carry the full names.
func renderMermaid(doc laneDoc) (string, error) {
	lines := []string{flowchartKind}
	line := func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}
	namePrefix := repoNamePrefix(doc.Repo)

	line("%s[%s]", prNodeID, mermaidLabel("PR opened or updated (main or master)"))
	if len(doc.Phases) > 0 {
		line("%s --> %s", prNodeID, phaseNodeID(0))
	}
	for i, group := range doc.Phases {
		line("subgraph %s[%s]", phaseNodeID(i), mermaidLabel(phaseNodeTitle(i, group)))
		line("    %s", subgraphDirection)
		for j, job := range group.Jobs {
			line("    %s[%s]", phaseLaneNodeID(i, j), mermaidLabel(diagramLaneName(job, namePrefix)))
		}
		line("end")
		if i+1 < len(doc.Phases) {
			line("%s -->|%s| %s", phaseNodeID(i), mermaidLabel(allSuccessLabel(doc.Phases[i].Phase)), phaseNodeID(i+1))
		}
	}
	if len(doc.ManualRequired) > 0 {
		line("%s[%s]", reviewNodeID, mermaidLabel("lgtm + approved or skip-review"))
		line("subgraph %s[%s]", manualNodeID, mermaidLabel("Manual-required jobs (review labels)"))
		line("    %s", subgraphDirection)
		for j, job := range doc.ManualRequired {
			line("    %s[%s]", manualLaneNodeID(j), mermaidLabel(diagramLaneName(job, namePrefix)))
		}
		line("end")
		line("%s --> %s", reviewNodeID, manualNodeID)
	}

	chart := strings.Join(lines, "\n")
	if err := validateMermaid(chart); err != nil {
		return "", fmt.Errorf("generated mermaid is invalid: %w", err)
	}
	return chart, nil
}

// phaseNodeTitle returns the subgraph title of the phase group at index i.
func phaseNodeTitle(index int, group phaseGroup) string {
	if index == 0 {
		return fmt.Sprintf("Phase %d - started by Prow", group.Phase)
	}
	return fmt.Sprintf("Phase %d - requested by the plugin", group.Phase)
}

func allSuccessLabel(phase int) string {
	return fmt.Sprintf("all phase %d statuses are success", phase)
}

// repoNamePrefix returns the presubmit name prefix Prow derives from the
// repo key (pull-<repo>-), which the diagram strips for readability.
func repoNamePrefix(repo string) string {
	return "pull-" + path.Base(repo) + "-"
}

// diagramLaneName renders a lane's diagram line: the job name without the
// repo's pull-<repo>- prefix, marked when the lane is optional.
func diagramLaneName(job config.Presubmit, namePrefix string) string {
	name := strings.TrimPrefix(job.Name, namePrefix)
	if job.Optional {
		name += " (optional)"
	}
	return name
}

// anyLaneNameHasPrefix reports whether any job name carries the prefix.
func anyLaneNameHasPrefix(jobs []config.Presubmit, namePrefix string) bool {
	for _, job := range jobs {
		if strings.HasPrefix(job.Name, namePrefix) {
			return true
		}
	}
	return false
}

// mermaidLabel escapes s for use inside a double-quoted Mermaid label and
// returns the quoted label.
func mermaidLabel(s string) string {
	return `"` + escapeMermaidText(s) + `"`
}

// escapeMermaidText escapes text for use inside a double-quoted Mermaid label.
func escapeMermaidText(s string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
	).Replace(s)
}

// validateMermaid performs structural checks on a generated flowchart
// definition: balanced quotes per line, subgraph/end pairing, direction
// statements only inside subgraphs, and edges that reference declared nodes
// or subgraphs. It is a lint, not a full Mermaid parser.
func validateMermaid(chart string) error {
	lines := strings.Split(chart, "\n")
	defined := make(map[string]bool)
	subgraphs, ends := 0, 0
	for _, ln := range lines {
		if strings.Count(ln, `"`)%2 != 0 {
			return fmt.Errorf("unbalanced quotes in mermaid line %q", ln)
		}
		trimmed := strings.TrimSpace(ln)
		switch {
		case trimmed == "" || trimmed == flowchartKind || trimmed == subgraphDirection:
			continue
		case trimmed == "end":
			ends++
		case strings.HasPrefix(trimmed, "subgraph "):
			subgraphs++
			id, ok := mermaidNodeID(trimmed[len("subgraph "):])
			if !ok {
				return fmt.Errorf("cannot parse subgraph definition %q", trimmed)
			}
			defined[id] = true
		case strings.Contains(trimmed, "-->"):
			// Edges are validated in the pass below.
		default:
			id, ok := mermaidNodeID(trimmed)
			if !ok {
				return fmt.Errorf("cannot parse mermaid line %q", trimmed)
			}
			defined[id] = true
		}
	}
	if subgraphs != ends {
		return fmt.Errorf("%d subgraphs but %d end statements", subgraphs, ends)
	}
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if !strings.Contains(trimmed, "-->") {
			continue
		}
		from, to, ok := mermaidEdgeEndpoints(trimmed)
		if !ok {
			return fmt.Errorf("cannot parse mermaid edge %q", trimmed)
		}
		if !defined[from] || !defined[to] {
			return fmt.Errorf("mermaid edge %q references an undefined node", trimmed)
		}
	}
	return nil
}

// mermaidNodeID extracts the identifier from a node or subgraph definition
// such as `phase_0["Phase 0"]`.
func mermaidNodeID(def string) (string, bool) {
	idx := strings.IndexByte(def, '[')
	if idx <= 0 {
		return "", false
	}
	id := strings.TrimSpace(def[:idx])
	if id == "" || strings.ContainsAny(id, `"[`) {
		return "", false
	}
	return id, true
}

// mermaidEdgeEndpoints extracts the from and to identifiers of an edge,
// dropping an optional |"label"| section.
func mermaidEdgeEndpoints(edge string) (string, string, bool) {
	parts := strings.SplitN(edge, "-->", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	from := strings.TrimSpace(parts[0])
	rest := parts[1]
	if idx := strings.IndexByte(rest, '|'); idx >= 0 {
		last := strings.LastIndexByte(rest, '|')
		if last <= idx {
			return "", "", false
		}
		rest = rest[last+1:]
	}
	to := strings.TrimSpace(rest)
	if from == "" || to == "" {
		return "", "", false
	}
	return from, to, true
}
