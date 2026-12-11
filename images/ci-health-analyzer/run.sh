#!/usr/bin/env bash
# This file is part of the KubeVirt project
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#
# Copyright the KubeVirt Authors.

set -euo pipefail

pr="$(jq -er '.refs |
  select(.org == "kubevirt" and .repo == "kubevirt" and (.pulls | length) == 1) |
  .pulls[0].number | select(type == "number" and . > 0)' <<<"${JOB_SPEC:?}")"
head="$(jq -er '.refs.pulls[0].sha |
  select(test("^[a-f0-9]{40}$"))' <<<"${JOB_SPEC}")"
url="https://github.com/kubevirt/kubevirt/pull/${pr}"

case "${1:?use analyze or comment}" in
  analyze)
    : "${ENMAAS_KEY:?ENMAAS_KEY must be supplied by the Prow preset}"
    trap 'touch /report/failed' ERR
    export HOME=/tmp/ci-health-home
    mkdir -p "${HOME}"
    model="${OPENCODE_MODEL:-openai/gpt-6.1-sol}"
    session="pr-${pr}-${BUILD_ID:?}"
    dir="output/tmp/sessions/${session}"
    summary="output/tmp/summary-${session}.yaml"
    mkdir -p "${dir}"

    env -u ENMAAS_KEY ci-failures --session-id "${session}" analyze-pr "${url}" \
      2>"${dir}/collection.log"
    env -u ENMAAS_KEY ci-failures --session-id "${session}" summarize-session \
      >"${summary}"
    opencode --standalone run --format json --agent ci-analysis \
      --model "${model}" --title "PR CI failure analysis" \
      --file "${summary}" --file "${dir}/collection.log" \
      "Load the analyze-pr-builds skill using the skill tool and analyze ${url}.
      The skill's data-generation commands have already run for session ${session}.
      Follow its analysis and output instructions using the attached summary,
      collector diagnostics, and cached logs. Explicitly disclose skipped builds,
      missing evidence, and uncertain conclusions. Do not analyze the
      pull-kubevirt-analyze-pr-builds job itself. Do not run follow-up skills,
      change files, post comments, or trigger tests. Return concise Markdown only." \
      >/tmp/agent-events.jsonl

    jq -ers '
      if any(.[]; .type == "error") then error("OpenCode failed") else . end |
      if any(.[]; .type == "step_finish" and .part.reason == "stop")
      then . else error("No completed response") end |
      reduce .[] as $e ({id: null, text: ""};
        if $e.type != "text" then .
        elif $e.part.messageID == .id then .text += $e.part.text
        else {id: $e.part.messageID, text: $e.part.text} end) |
      .text | select(length > 0) |
      if length > 50000 then .[:50000] + "\n\n_(Report truncated.)_" else . end |
      gsub("\r\n?"; "\n") | gsub("<"; "&lt;") | gsub("@"; "@\u200b") |
      gsub("(?m)^(?<indent>[\\t ]*)/"; "\u200b\(.indent)/")
    ' /tmp/agent-events.jsonl >/tmp/findings.md
    {
      printf '## CI analysis (PoC)\n\nHead: `%s`\n\n' "${head}"
      printf 'Best-effort automated findings; evidence may be incomplete.\n\n'
      cat /tmp/findings.md
      printf '\n\n🤖 Assisted by OpenCode using model %s\n' "${model}"
    } >/report/report.tmp
    mv /report/report.tmp /report/report.md
    ;;
  comment)
    unset ENMAAS_KEY
    while [[ ! -f /report/report.md ]]; do
      [[ ! -f /report/failed ]] || exit 1
      sleep 2
    done
    export GH_TOKEN="$(cat /etc/github/oauth)"
    current="$(gh api "repos/kubevirt/kubevirt/pulls/${pr}" --jq .head.sha)"
    [[ "${current}" == "${head}" ]] || {
      echo "PR head changed; trigger analysis again." >&2
      exit 1
    }
    gh pr comment "${url}" --body-file /report/report.md
    ;;
  *) echo "use analyze or comment" >&2; exit 1 ;;
esac
