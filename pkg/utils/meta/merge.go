// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"go.yaml.in/yaml/v4"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
)

// mergeContext carries the merge mode and out-of-band comment indentation levels through a document merge.
type mergeContext struct {
	mode          configv1alpha1.MergeMode
	oldLevels     *commentLevels
	newLevels     *commentLevels
	currentLevels *commentLevels
	resultLevels  *commentLevels
}

// mergeDocument performs a three-way merge on a single parsed YAML document and encodes the result.
func mergeDocument(oldDoc, newDoc, currentDoc *document, mode configv1alpha1.MergeMode) ([]byte, error) {
	oldRoot := docRootNode(oldDoc)
	newRoot := docRootNode(newDoc)
	currentRoot := docRootNode(currentDoc)

	mc := &mergeContext{
		mode:          mode,
		oldLevels:     docCommentLevels(oldDoc),
		newLevels:     docCommentLevels(newDoc),
		currentLevels: docCommentLevels(currentDoc),
		resultLevels:  newCommentLevels(),
	}

	result, _ := mc.mergeNode(documentContent(oldRoot), documentContent(newRoot), documentContent(currentRoot))
	mergedDoc := &yaml.Node{
		Kind:    yaml.DocumentNode,
		Content: []*yaml.Node{result},
	}
	mc.mergeNodeComments(oldRoot, newRoot, currentRoot, mergedDoc)
	return encodeWithCommentLevels(mergedDoc, mc.resultLevels)
}

func docRootNode(doc *document) *yaml.Node {
	if doc == nil || doc.node == nil {
		return &yaml.Node{}
	}
	return doc.node
}

func docCommentLevels(doc *document) *commentLevels {
	if doc == nil {
		return nil
	}
	return doc.levels
}

// mergeNode merges compatible collections recursively and treats type changes as atomic replacements.
// The second return value reports a conflicting atomic replacement; collection conflicts are handled per entry.
func (mc *mergeContext) mergeNode(oldDefault, newDefault, current *yaml.Node) (*yaml.Node, bool) {
	oldDefault = documentContent(oldDefault)
	var result *yaml.Node
	var conflict bool
	switch {
	case canMergeCollection(yaml.MappingNode, oldDefault, newDefault, current):
		result = mc.mergeMapping(oldDefault, newDefault, current)
	case canMergeCollection(yaml.SequenceNode, oldDefault, newDefault, current):
		result = mc.mergeSequence(oldDefault, newDefault, current)
	default:
		defaultChanged := !nodesEqual(oldDefault, newDefault, false)
		userChanged := !nodesEqual(oldDefault, current, false)
		if defaultChanged && !userChanged {
			result = copyNode(newDefault)
			mc.resultLevels.copySubtree(result, mc.newLevels)
		} else {
			result = copyNode(current)
			mc.resultLevels.copySubtree(result, mc.currentLevels)
		}
		conflict = oldDefault.Kind != 0 && defaultChanged && userChanged && !nodesEqual(newDefault, current, false)
	}
	// Merge comments independently of which version supplied the value.
	mc.mergeNodeComments(oldDefault, newDefault, current, result)
	return result, conflict
}

func canMergeCollection(kind yaml.Kind, oldDefault, newDefault, current *yaml.Node) bool {
	return current.Kind == kind && newDefault.Kind == kind && current.Tag == newDefault.Tag &&
		(oldDefault.Kind == 0 || oldDefault.Kind == kind && oldDefault.Tag == newDefault.Tag)
}

// mergeMapping preserves surviving current keys in place and appends truly new default keys in default order.
func (mc *mergeContext) mergeMapping(oldDefault, newDefault, current *yaml.Node) *yaml.Node {
	oldEntries := mappingEntries(oldDefault)
	newEntries := mappingEntries(newDefault)
	currentEntries := mappingEntries(current)
	result := copyNode(current)
	result.Content = nil

	for i := 0; i < len(current.Content); i += 2 {
		currentEntry := mappingEntry{key: current.Content[i], value: current.Content[i+1]}
		key := currentEntry.key.Value
		oldEntry, existedInOld := oldEntries[key]
		newEntry, existsInNew := newEntries[key]
		if !existsInNew {
			if !existedInOld {
				mc.resultLevels.copySubtree(currentEntry.key, mc.currentLevels)
				mc.resultLevels.copySubtree(currentEntry.value, mc.currentLevels)
				result.Content = append(result.Content, currentEntry.key, currentEntry.value)
			}
			continue
		}
		keyNode, valueNode := mc.mergeMappingEntry(oldEntry, newEntry, currentEntry)
		result.Content = append(result.Content, keyNode, valueNode)
	}

	for i := 0; i < len(newDefault.Content); i += 2 {
		keyNode, valueNode := newDefault.Content[i], newDefault.Content[i+1]
		_, existsInCurrent := currentEntries[keyNode.Value]
		_, existedInOld := oldEntries[keyNode.Value]
		if !existsInCurrent && !existedInOld {
			mc.resultLevels.copySubtree(keyNode, mc.newLevels)
			mc.resultLevels.copySubtree(valueNode, mc.newLevels)
			result.Content = append(result.Content, keyNode, valueNode)
		}
	}
	return result
}

func (mc *mergeContext) mergeMappingEntry(oldDefault, newDefault, current mappingEntry) (*yaml.Node, *yaml.Node) {
	keyNode := copyNode(current.key)
	mc.mergeNodeComments(documentContent(oldDefault.key), newDefault.key, current.key, keyNode)
	valueNode, conflict := mc.mergeNode(oldDefault.value, newDefault.value, current.value)
	if mc.mode == configv1alpha1.MergeModeHint {
		switch {
		case conflict:
			annotateConflict(keyNode, valueNode, newDefault.value, mc.resultLevels)
		case nodesEqual(newDefault.value, valueNode, false):
			stripGLKAnnotations(mc.resultLevels, keyNode, valueNode)
		}
	}
	return keyNode, valueNode
}
