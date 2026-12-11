// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

type mappingEntry struct {
	key, value *yaml.Node
}

// mappingEntries indexes both nodes of each entry. An absent or non-mapping node has no entries.
func mappingEntries(node *yaml.Node) map[string]mappingEntry {
	result := make(map[string]mappingEntry)
	if node == nil || node.Kind != yaml.MappingNode {
		return result
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		result[node.Content[i].Value] = mappingEntry{key: node.Content[i], value: node.Content[i+1]}
	}
	return result
}

// documentContent unwraps a document and represents absent content as an empty node.
func documentContent(node *yaml.Node) *yaml.Node {
	if node == nil {
		return &yaml.Node{}
	}
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) == 0 {
			return &yaml.Node{}
		}
		return node.Content[0]
	}
	return node
}

// copyNode shallow-copies a node; callers rebuilding a collection replace Content separately.
func copyNode(node *yaml.Node) *yaml.Node {
	result := *node
	return &result
}

// validateUniqueKeys recursively checks that no YAML mapping contains duplicate keys.
func validateUniqueKeys(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.MappingNode {
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i]
			id := k.Tag + "\x00" + k.Value
			if _, exists := seen[id]; exists {
				return fmt.Errorf("line %d: mapping key %q already defined", k.Line, k.Value)
			}
			seen[id] = struct{}{}
			if err := validateUniqueKeys(node.Content[i+1]); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range node.Content {
		if err := validateUniqueKeys(child); err != nil {
			return err
		}
	}
	return nil
}

type nodePair struct {
	a, b *yaml.Node
}

// nodesEqual compares node kinds, YAML tags, and values.
// Comparing comments also makes mapping order significant; otherwise mapping order is ignored.
func nodesEqual(a, b *yaml.Node, compareComments bool) bool {
	return nodesEqualVisited(a, b, compareComments, nil)
}

func nodesEqualVisited(a, b *yaml.Node, compareComments bool, visited map[nodePair]bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Tag != b.Tag {
		return false
	}

	if compareComments {
		if a.HeadComment != b.HeadComment ||
			a.LineComment != b.LineComment ||
			a.FootComment != b.FootComment {
			return false
		}
	}

	switch a.Kind {
	case yaml.ScalarNode:
		return a.Value == b.Value
	case yaml.AliasNode:
		if a.Value != b.Value {
			return false
		}
		if a.Alias == nil || b.Alias == nil {
			return a.Alias == b.Alias
		}
		if visited == nil {
			visited = make(map[nodePair]bool)
		}
		pair := nodePair{a: a.Alias, b: b.Alias}
		if visited[pair] {
			return true
		}
		visited[pair] = true
		return nodesEqualVisited(a.Alias, b.Alias, compareComments, visited)
	case yaml.DocumentNode:
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := range a.Content {
			if !nodesEqualVisited(a.Content[i], b.Content[i], compareComments, visited) {
				return false
			}
		}
		return true
	case yaml.SequenceNode:
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := range a.Content {
			if !nodesEqualVisited(a.Content[i], b.Content[i], compareComments, visited) {
				return false
			}
		}
		return true
	case yaml.MappingNode:
		if len(a.Content) != len(b.Content) {
			return false
		}
		if compareComments {
			for i := range a.Content {
				if !nodesEqualVisited(a.Content[i], b.Content[i], true, visited) {
					return false
				}
			}
		} else {
			aMap := mappingEntries(a)
			bMap := mappingEntries(b)
			if len(aMap) != len(bMap) {
				return false
			}
			for key, aEntry := range aMap {
				bEntry, exists := bMap[key]
				if !exists ||
					!nodesEqualVisited(aEntry.key, bEntry.key, false, visited) ||
					!nodesEqualVisited(aEntry.value, bEntry.value, false, visited) {
					return false
				}
			}
		}
		return true
	}
	return true
}

// nodeComparisonKey builds a deterministic, comment-free, mapping-order-independent key for set comparisons.
func nodeComparisonKey(node *yaml.Node) string {
	var b strings.Builder
	writeComparisonKey(&b, node, nil)
	return b.String()
}

func writeComparisonKey(b *strings.Builder, node *yaml.Node, visited map[*yaml.Node]bool) {
	if node == nil {
		b.WriteString("nil;")
		return
	}
	switch node.Kind {
	case yaml.ScalarNode:
		fmt.Fprintf(b, "S(%d:%s=%d:%s);", len(node.Tag), node.Tag, len(node.Value), node.Value)
	case yaml.AliasNode:
		fmt.Fprintf(b, "A(%d:%s->", len(node.Value), node.Value)
		if node.Alias != nil {
			if visited == nil {
				visited = make(map[*yaml.Node]bool)
			}
			if !visited[node.Alias] {
				visited[node.Alias] = true
				writeComparisonKey(b, node.Alias, visited)
				delete(visited, node.Alias)
			}
		}
		b.WriteString(");")
	case yaml.SequenceNode:
		fmt.Fprintf(b, "Q(%d:%s[", len(node.Tag), node.Tag)
		for _, item := range node.Content {
			writeComparisonKey(b, item, visited)
		}
		b.WriteString("]);")
	case yaml.MappingNode:
		fmt.Fprintf(b, "M(%d:%s{", len(node.Tag), node.Tag)
		entries := make([]string, 0, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			var eb strings.Builder
			writeComparisonKey(&eb, node.Content[i], visited)
			eb.WriteByte(':')
			writeComparisonKey(&eb, node.Content[i+1], visited)
			entries = append(entries, eb.String())
		}
		slices.Sort(entries)
		for _, e := range entries {
			b.WriteString(e)
		}
		b.WriteString("});")
	case yaml.DocumentNode:
		b.WriteString("D(")
		for _, child := range node.Content {
			writeComparisonKey(b, child, visited)
		}
		b.WriteString(");")
	default:
		fmt.Fprintf(b, "K(%d:%s);", node.Kind, node.Tag)
	}
}
