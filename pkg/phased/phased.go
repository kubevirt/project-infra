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

// Package phased provides the pure, shared pieces of the phased external
// plugin's lane-ordering model: which presubmit jobs participate in the
// status-driven phases, how they group into phases, which jobs the
// label-driven path considers manual-required, and how status contexts are
// matched. The phased plugin and the phased-lanes documentation generator
// both build on these helpers so their view of the lane order cannot drift
// apart.
package phased

import (
	"sort"
	"strconv"

	"sigs.k8s.io/prow/pkg/config"
)

// PhaseAnnotationKey is the presubmit annotation that opts a job into the
// phased plugin's status-driven progression. Values must parse as an
// integer; phases are ordered numerically and need not be contiguous.
const PhaseAnnotationKey = "phased.kubevirt.io/phase"

// InvalidPhaseAnnotation describes a presubmit whose phase annotation is
// present but does not parse as an integer. The phased plugin logs and skips
// such jobs; consumers surface them as warnings.
type InvalidPhaseAnnotation struct {
	// Job is the name of the presubmit carrying the annotation.
	Job string
	// Annotation is the raw annotation value.
	Annotation string
}

// GroupJobsByPhase groups the presubmits carrying a valid phase annotation,
// mirroring the phased plugin: jobs without the annotation do not
// participate, invalid integer values are skipped and reported in invalid,
// and the returned phases are sorted in ascending order. Phases need not be
// contiguous, and negative values are grouped as-is because strconv.Atoi
// accepts them.
func GroupJobsByPhase(presubmits []config.Presubmit) (phaseJobs map[int][]config.Presubmit, sortedPhases []int, invalid []InvalidPhaseAnnotation) {
	phases := make(map[int][]config.Presubmit)
	for _, ps := range presubmits {
		phaseStr, ok := ps.JobBase.Annotations[PhaseAnnotationKey]
		if !ok {
			continue
		}
		phase, err := strconv.Atoi(phaseStr)
		if err != nil {
			invalid = append(invalid, InvalidPhaseAnnotation{Job: ps.Name, Annotation: phaseStr})
			continue
		}
		phases[phase] = append(phases[phase], ps)
	}
	sorted := make([]int, 0, len(phases))
	for phase := range phases {
		sorted = append(sorted, phase)
	}
	sort.Ints(sorted)
	return phases, sorted, invalid
}

// IsManualRequired reports whether the presubmit matches the phased plugin's
// manual-required filter for the label-driven path: the job must not carry a
// phase annotation (a present-but-invalid or empty value also excludes it),
// must be required (not optional), must not run automatically (always_run),
// and must not have path-based conditions (run_if_changed /
// skip_if_only_changed). Branch eligibility is evaluated separately by
// callers via Presubmit.CouldRun after config.SetPresubmitRegexes.
func IsManualRequired(p config.Presubmit) bool {
	if _, phased := p.Annotations[PhaseAnnotationKey]; phased {
		return false
	}
	return !p.Optional && !p.AlwaysRun &&
		p.RegexpChangeMatcher.RunIfChanged == "" &&
		p.RegexpChangeMatcher.SkipIfOnlyChanged == ""
}

// JobContext returns the GitHub status context the phased plugin matches for
// a presubmit: the explicit context when configured, otherwise the job name.
func JobContext(job config.Presubmit) string {
	if job.Context != "" {
		return job.Context
	}
	return job.Name
}
