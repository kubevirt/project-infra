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

	"kubevirt.io/project-infra/pkg/phased"
	"sigs.k8s.io/prow/pkg/config"
)

// mainBranch is the branch the unannotated lane groups are evaluated for. The
// phased plugin only acts on kubevirt/kubevirt PRs against main or master.
const mainBranch = "main"

// phaseGroup holds the lanes of one phase, in job config order.
type phaseGroup struct {
	Phase int
	Jobs  []config.Presubmit
}

// laneDoc is the fully evaluated lane model that the renderer turns into a
// Markdown page.
type laneDoc struct {
	// Repo is the org/repo key the lanes belong to.
	Repo string
	// InputPath is the job config file the model was evaluated from.
	InputPath string
	// Phases are the status-driven phase groups, ordered by ascending phase.
	Phases []phaseGroup
	// Invalid holds jobs whose phase annotation does not parse as an integer.
	Invalid []phased.InvalidPhaseAnnotation
	// InvalidJobs holds the full presubmits behind Invalid: the annotation
	// only opts a job into the phases, it never disables the job's Prow
	// trigger or merge requirement.
	InvalidJobs []config.Presubmit
	// Automatic holds the unannotated jobs Prow starts by itself (always_run
	// or path conditions) that run against main, in job config order.
	Automatic []config.Presubmit
	// ManualRequired holds the unannotated jobs matching the plugin's
	// manual-required filter (label-driven) that run against main, in job
	// config order.
	ManualRequired []config.Presubmit
	// ManualOnly holds the unannotated optional jobs without an automatic
	// trigger that run against main; they only run when explicitly requested.
	ManualOnly []config.Presubmit
}

// loadLaneDoc reads the presubmits of repo from the Prow job config at
// inputPath and evaluates the phased plugin's lane model on them.
func loadLaneDoc(inputPath, repo string) (laneDoc, error) {
	jobConfig, err := config.ReadJobConfig(inputPath)
	if err != nil {
		return laneDoc{}, fmt.Errorf("reading job config %q: %w", inputPath, err)
	}
	presubmits, ok := jobConfig.PresubmitsStatic[repo]
	if !ok || len(presubmits) == 0 {
		return laneDoc{}, fmt.Errorf("no presubmits found for %q in %q", repo, inputPath)
	}
	// ReadJobConfig parses but does not expand or validate the config, so the
	// branch and change matcher regexes must be compiled before any branch
	// eligibility check. This mirrors what config.Load does for the plugin.
	if err := config.SetPresubmitRegexes(presubmits); err != nil {
		return laneDoc{}, fmt.Errorf("compiling regexes for the presubmits of %q: %w", repo, err)
	}

	doc := laneDoc{Repo: repo, InputPath: inputPath}
	jobs, sortedPhases, invalid := phased.GroupJobsByPhase(presubmits)
	doc.Invalid = invalid
	for _, phase := range sortedPhases {
		doc.Phases = append(doc.Phases, phaseGroup{Phase: phase, Jobs: jobs[phase]})
	}
	// Jobs with an invalid phase annotation are part of no phase, but their
	// Prow trigger and merge requirement are unaffected, so keep the full
	// jobs for the merge-blocking summary next to the warnings.
	invalidJobs := make(map[string]bool, len(invalid))
	for _, entry := range invalid {
		invalidJobs[entry.Job] = true
	}
	for _, ps := range presubmits {
		if invalidJobs[ps.Name] {
			doc.InvalidJobs = append(doc.InvalidJobs, ps)
		}
	}
	// Annotated jobs are covered by the phase groups, or by the warnings
	// section when their annotation is invalid; every unannotated job falls
	// into exactly one of the three remaining groups.
	for _, ps := range presubmits {
		if _, annotated := ps.Annotations[phased.PhaseAnnotationKey]; annotated {
			continue
		}
		// The plugin runs the manual-required predicate through
		// pjutil.FilterPresubmits, which applies the branch matcher even to
		// forced jobs; Prow applies the same matcher to automatic jobs.
		if !ps.CouldRun(mainBranch) {
			continue
		}
		switch {
		case isAutomatic(ps):
			doc.Automatic = append(doc.Automatic, ps)
		case phased.IsManualRequired(ps):
			doc.ManualRequired = append(doc.ManualRequired, ps)
		default:
			doc.ManualOnly = append(doc.ManualOnly, ps)
		}
	}
	return doc, nil
}

// isAutomatic reports whether Prow starts the job by itself, without a
// manual /test request: always_run jobs and jobs with path conditions
// (run_if_changed / skip_if_only_changed).
func isAutomatic(p config.Presubmit) bool {
	return p.AlwaysRun ||
		p.RegexpChangeMatcher.RunIfChanged != "" ||
		p.RegexpChangeMatcher.SkipIfOnlyChanged != ""
}
