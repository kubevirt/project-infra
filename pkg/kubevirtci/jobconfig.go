/*
Copyright 2026 The KubeVirt Authors.
Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at
    http://www.apache.org/licenses/LICENSE-2.0
Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package kubevirtci

import (
	"bytes"
	"fmt"

	yamlv3 "go.yaml.in/yaml/v3"
	"sigs.k8s.io/prow/pkg/config"
	"sigs.k8s.io/yaml"
)

// MarshalJobConfig marshals a Prow job config into YAML.
//
// Marshaling uses sigs.k8s.io/yaml, which marshals via encoding/json, so the
// json struct tags are honored just like before. The resulting YAML is then
// post-processed because some fields cannot be omitted via json tags alone:
// Kubernetes container names have no omitempty tag, and zero-valued structs
// such as v1.ResourceRequirements are not omitted by encoding/json and render
// as empty mappings. Both are equivalent to an absent field for Prow but would
// produce unnecessary churn in the generated configuration files.
//
// The post-processing preserves the ordering and formatting produced by
// sigs.k8s.io/yaml to keep the generated files stable.
func MarshalJobConfig(jobConfig *config.JobConfig) ([]byte, error) {
	marshalledConfig, err := yaml.Marshal(jobConfig)
	if err != nil {
		return nil, fmt.Errorf("marshaling job config: %w", err)
	}

	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(marshalledConfig, &doc); err != nil {
		return nil, fmt.Errorf("parsing marshaled job config: %w", err)
	}

	stripEmptyMappings(&doc)
	stripEmptyContainerNames(&doc)

	var buf bytes.Buffer
	enc := yamlv3.NewEncoder(&buf)
	enc.SetIndent(2)
	enc.CompactSeqIndent()
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("encoding job config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("closing job config encoder: %w", err)
	}
	return buf.Bytes(), nil
}

// stripEmptyMappings removes mapping entries whose value renders as an empty
// map. Empty maps have the same meaning as an absent field for Prow job
// configuration, but they produce unnecessary churn in the generated files.
func stripEmptyMappings(node *yamlv3.Node) {
	if node == nil {
		return
	}

	switch node.Kind {
	case yamlv3.DocumentNode, yamlv3.SequenceNode:
		for _, child := range node.Content {
			stripEmptyMappings(child)
		}
	case yamlv3.MappingNode:
		filtered := make([]*yamlv3.Node, 0, len(node.Content))
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			stripEmptyMappings(value)
			if value.Kind == yamlv3.MappingNode && len(value.Content) == 0 {
				continue
			}
			filtered = append(filtered, key, value)
		}
		node.Content = filtered
	}
}

func stripEmptyContainerNames(node *yamlv3.Node) {
	stripEmptyContainerNamesInPodSpec(node, false)
}

func stripEmptyContainerNamesInPodSpec(node *yamlv3.Node, inPodSpec bool) {
	if node == nil {
		return
	}

	switch node.Kind {
	case yamlv3.DocumentNode, yamlv3.SequenceNode:
		for _, child := range node.Content {
			stripEmptyContainerNamesInPodSpec(child, inPodSpec)
		}
	case yamlv3.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			if key.Value == "spec" && value.Kind == yamlv3.MappingNode && mappingHasAnyKey(value, "containers", "initContainers") {
				stripEmptyContainerNamesInPodSpec(value, true)
				continue
			}
			if inPodSpec && (key.Value == "containers" || key.Value == "initContainers") {
				stripEmptyNamesFromContainerSequence(value)
				continue
			}
			stripEmptyContainerNamesInPodSpec(value, inPodSpec)
		}
	}
}

func mappingHasAnyKey(node *yamlv3.Node, keys ...string) bool {
	if node == nil || node.Kind != yamlv3.MappingNode {
		return false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		for _, key := range keys {
			if node.Content[i].Value == key {
				return true
			}
		}
	}
	return false
}

func stripEmptyNamesFromContainerSequence(seq *yamlv3.Node) {
	if seq == nil || seq.Kind != yamlv3.SequenceNode {
		return
	}

	for _, item := range seq.Content {
		if item.Kind != yamlv3.MappingNode {
			continue
		}

		filtered := make([]*yamlv3.Node, 0, len(item.Content))
		for i := 0; i+1 < len(item.Content); i += 2 {
			key := item.Content[i]
			value := item.Content[i+1]
			if key.Value == "name" && value.Kind == yamlv3.ScalarNode && value.Value == "" {
				continue
			}
			filtered = append(filtered, key, value)
		}
		item.Content = filtered

		for i := 1; i+1 < len(item.Content); i += 2 {
			stripEmptyContainerNamesInPodSpec(item.Content[i+1], true)
		}
	}
}
