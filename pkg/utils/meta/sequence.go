// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"go.yaml.in/yaml/v4"
)

// candidateIdentityKeys is the ordered list of field names tried when detecting the identity key for keyed-sequence merging.
var candidateIdentityKeys = []string{"name", "id", "key"}

// mergeSequence selects identity, positional, or set matching. Modified sequences keep current item order;
// unchanged sequences follow the new default, while matched mapping items still preserve their key order.
func (mc *mergeContext) mergeSequence(oldDefault, newDefault, current *yaml.Node) *yaml.Node {
	result := copyNode(newDefault)
	identityKey := detectIdentityKey(oldDefault, newDefault, current)
	switch {
	case identityKey != "":
		result.Content = mc.mergeKeyedSequence(oldDefault, newDefault, current, identityKey)
	case len(oldDefault.Content) == len(newDefault.Content) && len(newDefault.Content) == len(current.Content) && allMappings(oldDefault, newDefault, current):
		result.Content = mc.mergePositionalSequence(oldDefault, newDefault, current)
	case nodesEqual(oldDefault, current, true):
		// Without a stable mapping-item match, an unchanged list can be replaced outright.
		result.Content = newDefault.Content
		for _, item := range newDefault.Content {
			mc.resultLevels.copySubtree(item, mc.newLevels)
		}
	default:
		result.Content = mc.mergeSetSequence(oldDefault, newDefault, current)
	}
	return result
}

func sequenceByIdentity(sequence *yaml.Node, identityKey string) map[string]*yaml.Node {
	result := make(map[string]*yaml.Node, len(sequence.Content))
	for _, item := range sequence.Content {
		result[mappingValue(item, identityKey)] = item
	}
	return result
}

func (mc *mergeContext) mergeKeyedSequence(oldDefault, newDefault, current *yaml.Node, identityKey string) []*yaml.Node {
	oldByID := sequenceByIdentity(oldDefault, identityKey)
	newByID := sequenceByIdentity(newDefault, identityKey)
	currentByID := sequenceByIdentity(current, identityKey)
	unchanged := nodesEqual(oldDefault, current, true)
	items := current.Content
	if unchanged {
		items = newDefault.Content
	}
	var result []*yaml.Node
	for _, item := range items {
		id := mappingValue(item, identityKey)
		currentItem, newItem := currentByID[id], newByID[id]
		switch {
		case currentItem == nil:
			mc.resultLevels.copySubtree(newItem, mc.newLevels)
			result = append(result, newItem)
		case newItem == nil:
			if oldByID[id] == nil {
				// Keep user additions, but drop items removed by the default.
				mc.resultLevels.copySubtree(currentItem, mc.currentLevels)
				result = append(result, currentItem)
			}
		default:
			merged, _ := mc.mergeNode(oldByID[id], newItem, currentItem)
			result = append(result, merged)
		}
	}
	if !unchanged {
		for _, newItem := range newDefault.Content {
			id := mappingValue(newItem, identityKey)
			if currentByID[id] == nil && oldByID[id] == nil {
				// Add truly new default items, without restoring user-deleted items.
				mc.resultLevels.copySubtree(newItem, mc.newLevels)
				result = append(result, newItem)
			}
		}
	}
	return result
}

func (mc *mergeContext) mergePositionalSequence(oldDefault, newDefault, current *yaml.Node) []*yaml.Node {
	result := make([]*yaml.Node, len(current.Content))
	for i := range current.Content {
		result[i], _ = mc.mergeNode(oldDefault.Content[i], newDefault.Content[i], current.Content[i])
	}
	return result
}

func sequenceSet(sequence *yaml.Node) map[string]bool {
	result := make(map[string]bool, len(sequence.Content))
	for _, item := range sequence.Content {
		result[nodeComparisonKey(item)] = true
	}
	return result
}

func (mc *mergeContext) mergeSetSequence(oldDefault, newDefault, current *yaml.Node) []*yaml.Node {
	oldSet := sequenceSet(oldDefault)
	newSet := sequenceSet(newDefault)
	currentSet := sequenceSet(current)
	var result []*yaml.Node

	for _, currentItem := range current.Content {
		key := nodeComparisonKey(currentItem)
		if !oldSet[key] || newSet[key] {
			mc.resultLevels.copySubtree(currentItem, mc.currentLevels)
			result = append(result, currentItem)
		}
	}

	for _, newItem := range newDefault.Content {
		key := nodeComparisonKey(newItem)
		if !oldSet[key] && !currentSet[key] {
			mc.resultLevels.copySubtree(newItem, mc.newLevels)
			result = append(result, newItem)
		}
	}

	return result
}

// detectIdentityKey returns the name of a field that can serve as a unique identity key for the items of a sequence, or "" when no such key can be detected.
// A key is considered valid when every mapping item in all non-empty sequences contains that field and all
// values for that field within the same sequence are unique (no duplicates within old/new/current).
func detectIdentityKey(oldDefault, newDefault, current *yaml.Node) string {
	if !allMappings(oldDefault, newDefault, current) {
		return ""
	}

	for _, candidate := range candidateIdentityKeys {
		if isValidIdentityKey(candidate, oldDefault, newDefault, current) {
			return candidate
		}
	}
	return ""
}

// isValidIdentityKey reports whether candidate is a valid identity key across the three sequences.
func isValidIdentityKey(candidate string, seqs ...*yaml.Node) bool {
	found := false
	for _, seq := range seqs {
		if len(seq.Content) == 0 {
			continue
		}
		seen := make(map[string]bool, len(seq.Content))
		for _, item := range seq.Content {
			val := mappingValue(item, candidate)
			if val == "" {
				return false // not all items have the key
			}
			if seen[val] {
				return false // duplicate identity value within the same sequence
			}
			seen[val] = true
			found = true
		}
	}
	return found
}

// mappingValue returns the scalar value of field key in a YAML mapping node, or "" when absent or non-scalar.
func mappingValue(node *yaml.Node, key string) string {
	if node.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key && node.Content[i+1].Kind == yaml.ScalarNode {
			return node.Content[i+1].Value
		}
	}
	return ""
}

// allMappings reports whether every item in each of the given sequences is a mapping node.
func allMappings(seqs ...*yaml.Node) bool {
	for _, seq := range seqs {
		for _, item := range seq.Content {
			if item.Kind != yaml.MappingNode {
				return false
			}
		}
	}
	return true
}
