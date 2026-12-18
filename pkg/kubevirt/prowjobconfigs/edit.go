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

package prowjobconfigs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	yamlv3 "go.yaml.in/yaml/v3"
	"sigs.k8s.io/prow/pkg/config"
	"sigs.k8s.io/yaml"
)

// EditJobConfig applies a typed transformation while retaining comments,
// unknown fields, and scalar styles. No-ops return the original bytes; actual
// changes may normalize wrapping and indentation. Errors return no output.
// Changes to shared aliases are rejected rather than implicitly modifying
// other jobs.
func EditJobConfig(source []byte, edit func(*config.JobConfig) error) ([]byte, error) {
	var jobConfig config.JobConfig
	if err := yaml.Unmarshal(source, &jobConfig); err != nil {
		return nil, fmt.Errorf("decode job configuration: %w", err)
	}
	before, err := json.Marshal(jobConfig)
	if err != nil {
		return nil, err
	}
	if err := edit(&jobConfig); err != nil {
		return nil, err
	}
	after, err := json.Marshal(jobConfig)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(before, after) {
		return source, nil
	}
	var document yamlv3.Node
	if err := yamlv3.Unmarshal(source, &document); err != nil {
		return nil, err
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yamlv3.MappingNode {
		return nil, fmt.Errorf("job configuration must be a YAML mapping")
	}
	if err := overlayJSON(document.Content[0], before, after); err != nil {
		return nil, fmt.Errorf("update original YAML: %w", err)
	}
	var output bytes.Buffer
	encoder := yamlv3.NewEncoder(&output)
	encoder.SetIndent(2)
	encoder.CompactSeqIndent()
	if err := encoder.Encode(&document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	var verified config.JobConfig
	if err := yaml.Unmarshal(output.Bytes(), &verified); err != nil {
		return nil, fmt.Errorf("edited configuration cannot be loaded: %w", err)
	}
	verifiedJSON, err := json.Marshal(verified)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(verifiedJSON, after) {
		return nil, fmt.Errorf("edited YAML does not match the requested job configuration")
	}
	return output.Bytes(), nil
}

func overlayJSON(node *yamlv3.Node, before, after json.RawMessage) error {
	if bytes.Equal(before, after) {
		return nil
	}
	if node.Kind == yamlv3.AliasNode {
		return fmt.Errorf("cannot modify shared YAML alias %q; edit its definition explicitly", node.Value)
	}
	if node.Kind == yamlv3.MappingNode && len(after) > 0 && after[0] == '{' {
		return overlayMapping(node, before, after)
	}
	if node.Kind == yamlv3.SequenceNode && len(after) > 0 && after[0] == '[' {
		return overlaySequence(node, before, after)
	}
	replacement, err := yamlNodeFromJSON(after)
	if err != nil {
		return err
	}
	replacement.HeadComment, replacement.LineComment, replacement.FootComment =
		node.HeadComment, node.LineComment, node.FootComment
	replacement.Anchor = node.Anchor
	if node.Kind == yamlv3.ScalarNode && node.Tag == replacement.Tag {
		replacement.Style = node.Style
	}
	*node = *replacement
	return nil
}

func overlayMapping(node *yamlv3.Node, before, after json.RawMessage) error {
	var oldFields, newFields map[string]json.RawMessage
	if len(before) > 0 {
		if err := json.Unmarshal(before, &oldFields); err != nil {
			return err
		}
	}
	if err := json.Unmarshal(after, &newFields); err != nil {
		return err
	}
	keys := map[string]bool{}
	for key := range oldFields {
		keys[key] = true
	}
	for key := range newFields {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		if bytes.Equal(oldFields[key], newFields[key]) {
			continue
		}
		position := -1
		for index := 0; index < len(node.Content); index += 2 {
			if node.Content[index].Value == key {
				position = index
				break
			}
		}
		value, present := newFields[key]
		if !present {
			if position >= 0 {
				node.Content = append(node.Content[:position], node.Content[position+2:]...)
			}
			continue
		}
		if position >= 0 {
			if err := overlayJSON(node.Content[position+1], oldFields[key], value); err != nil {
				return err
			}
			continue
		}
		added, err := yamlNodeFromJSON(value)
		if err != nil {
			return err
		}
		node.Content = append(node.Content, &yamlv3.Node{Kind: yamlv3.ScalarNode, Tag: "!!str", Value: key}, added)
	}
	return nil
}

func overlaySequence(node *yamlv3.Node, before, after json.RawMessage) error {
	var oldItems, newItems []json.RawMessage
	if len(before) > 0 {
		if err := json.Unmarshal(before, &oldItems); err != nil {
			return err
		}
	}
	if err := json.Unmarshal(after, &newItems); err != nil {
		return err
	}
	if len(oldItems) != len(node.Content) {
		return fmt.Errorf("sequence shape differs from the decoded job configuration")
	}
	positions := map[string]int{}
	for index, item := range oldItems {
		key := sequenceIdentity(item, index)
		if _, duplicate := positions[key]; duplicate {
			return fmt.Errorf("ambiguous sequence identity %q", key)
		}
		positions[key] = index
	}
	content := make([]*yamlv3.Node, 0, len(newItems))
	for index, item := range newItems {
		if position, exists := positions[sequenceIdentity(item, index)]; exists {
			original := node.Content[position]
			if err := overlayJSON(original, oldItems[position], item); err != nil {
				return err
			}
			content = append(content, original)
			continue
		}
		added, err := yamlNodeFromJSON(item)
		if err != nil {
			return err
		}
		content = append(content, added)
	}
	node.Content = content
	return nil
}

func yamlNodeFromJSON(data json.RawMessage) (*yamlv3.Node, error) {
	var document yamlv3.Node
	if err := yamlv3.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if len(document.Content) != 1 {
		return nil, fmt.Errorf("missing replacement YAML value")
	}
	// JSON is valid YAML, but its flow and quoting styles are inappropriate for
	// newly inserted source blocks. The YAML encoder selects necessary quotes.
	stack := []*yamlv3.Node{document.Content[0]}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node.Style = 0
		stack = append(stack, node.Content...)
	}
	return document.Content[0], nil
}

func sequenceIdentity(data json.RawMessage, index int) string {
	var item struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &item); err == nil && item.Name != "" {
		return "name:" + item.Name
	}
	return fmt.Sprintf("index:%d", index)
}
