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
// code fence) and validates its structure before returning it.
func renderMermaid(doc laneDoc) (string, error) {
	lines := []string{flowchartKind}
	line := func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}

	line("%s[%s]", prNodeID, mermaidLabel("PR opened or updated (main or master)"))
	if len(doc.Phases) > 0 {
		line("%s --> %s", prNodeID, phaseNodeID(0))
	}
	for i, group := range doc.Phases {
		line("subgraph %s[%s]", phaseNodeID(i), mermaidLabel(phaseTitle(doc, i)))
		for j, job := range group.Jobs {
			line("    %s[%s]", phaseLaneNodeID(i, j), mermaidLabel(laneLabel(job)))
		}
		line("end")
		if i+1 < len(doc.Phases) {
			line("%s -->|%s| %s", phaseNodeID(i), mermaidLabel(allSuccessLabel(group.Phase)), phaseNodeID(i+1))
		}
	}
	if len(doc.ManualRequired) > 0 {
		line("%s[%s]", reviewNodeID, mermaidLabel("lgtm + approved, or skip-review label"))
		line("subgraph %s[%s]", manualNodeID, mermaidLabel("Manual-required jobs - requested on review labels (main)"))
		for j, job := range doc.ManualRequired {
			line("    %s[%s]", manualLaneNodeID(j), mermaidLabel(laneLabel(job)))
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

// phaseTitle returns the subgraph title of the phase group at index i.
func phaseTitle(doc laneDoc, i int) string {
	if i == 0 {
		return fmt.Sprintf("Phase %d - started outside the phased plugin (typically Prow always_run)", doc.Phases[i].Phase)
	}
	return fmt.Sprintf("Phase %d - requested by the phased plugin once phase %d is fully green",
		doc.Phases[i].Phase, doc.Phases[i-1].Phase)
}

func allSuccessLabel(phase int) string {
	return fmt.Sprintf("all phase %d statuses are success", phase)
}

// laneLabel renders a lane's node label, marking optional lanes so the
// diagram shows they still count toward phase success.
func laneLabel(job config.Presubmit) string {
	if job.Optional {
		return job.Name + " (optional)"
	}
	return job.Name
}

// mermaidLabel escapes s for use inside a double-quoted Mermaid label and
// returns the quoted label.
func mermaidLabel(s string) string {
	escaped := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
	).Replace(s)
	return `"` + escaped + `"`
}

// validateMermaid performs structural checks on a generated flowchart
// definition: balanced quotes per line, subgraph/end pairing, and edges that
// only reference declared nodes or subgraphs. It is a lint, not a full
// Mermaid parser.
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
		case trimmed == "" || trimmed == flowchartKind:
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
