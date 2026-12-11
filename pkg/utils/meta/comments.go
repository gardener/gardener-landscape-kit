// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"strings"

	"go.yaml.in/yaml/v4"
)

const (
	// GLKDefaultPrefix is the comment prefix for GLK-managed default annotations.
	// It is exported so callers can use it as the strip anchor when removing annotations.
	GLKDefaultPrefix = "# Attention - new default: "
)

// stripGLKAnnotation removes a GLK-managed annotation from a single comment string.
// If the annotation is part of a multi-line comment, only the annotation line is removed.
// If the annotation is appended to a value's line comment (e.g. "# user note  # Attention …"), the prefix and everything after it is stripped.
func stripGLKAnnotation(comment string) string {
	stripped, _ := stripGLKAnnotationWithLevels(comment, nil)
	return stripped
}

func stripGLKAnnotationWithLevels(comment string, levels []int) (string, []int) {
	if !strings.Contains(comment, GLKDefaultPrefix) {
		return comment, levels
	}
	lines := strings.Split(comment, "\n")
	out := make([]string, 0, len(lines))
	var outLevels []int
	if len(levels) > 0 {
		outLevels = make([]int, 0, len(lines))
	}
	for i, line := range lines {
		before, _, found := strings.Cut(line, GLKDefaultPrefix)
		if !found {
			out = append(out, line)
			if len(levels) > 0 {
				outLevels = append(outLevels, levelAt(levels, i))
			}
			continue
		}
		stripped := strings.TrimRight(before, " \t")
		if stripped != "" {
			out = append(out, stripped)
			if len(levels) > 0 {
				outLevels = append(outLevels, levelAt(levels, i))
			}
		}
	}
	return strings.Join(out, "\n"), outLevels
}

// stripGLKAnnotations removes GLK-managed annotations from all comment fields of the given nodes.
func stripGLKAnnotations(resultLevels *commentLevels, nodes ...*yaml.Node) {
	for _, n := range nodes {
		if n == nil {
			continue
		}
		var headLvls, footLvls []int
		n.HeadComment, headLvls = stripGLKAnnotationWithLevels(n.HeadComment, resultLevels.get(n, slotHead))
		resultLevels.set(n, slotHead, headLvls)
		n.LineComment = stripGLKAnnotation(n.LineComment)
		n.FootComment, footLvls = stripGLKAnnotationWithLevels(n.FootComment, resultLevels.get(n, slotFoot))
		resultLevels.set(n, slotFoot, footLvls)
	}
}

// annotateConflict adds a GLK-managed annotation comment to resultValue (or resultKeyNode for multiline/complex nodes)
// indicating the current GLK default. This is used in MergeModeHint when an operator override conflicts with an updated GLK default.
func annotateConflict(resultKeyNode, resultValue, newDefaultNode *yaml.Node, resultLevels *commentLevels) {
	if newDefaultNode.Kind == yaml.ScalarNode && !strings.ContainsAny(newDefaultNode.Value, "\r\n") {
		annotation := GLKDefaultPrefix + newDefaultNode.Value
		// Strip any pre-existing GLK annotation before appending the current one, so repeated runs replace rather than accumulate.
		stripped := stripGLKAnnotation(resultValue.LineComment)
		if stripped != "" {
			resultValue.LineComment = stripped + "  " + annotation
		} else {
			resultValue.LineComment = annotation
		}
		return
	}

	// Multiline scalars and complex nodes are annotated via a head comment on the key node.
	var label string
	if newDefaultNode.Kind == yaml.ScalarNode {
		label = "(multiline value changed)"
	} else {
		label = "(complex node changed)"
	}

	head, headLvls := stripGLKAnnotationWithLevels(resultKeyNode.HeadComment, resultLevels.get(resultKeyNode, slotHead))
	annotation := GLKDefaultPrefix + label
	if head == "" {
		resultKeyNode.HeadComment = annotation
		resultLevels.set(resultKeyNode, slotHead, nil)
		return
	}
	resultKeyNode.HeadComment = head + "\n" + annotation
	if len(headLvls) > 0 {
		resultLevels.set(resultKeyNode, slotHead, append(append([]int(nil), headLvls...), -1))
	}
}

// mergeComment performs a three-way merge on a single comment string.
// If the default comment changed (old != new), the new default is applied — unless the user
// has also modified the comment (current != old), in which case the user's comment is kept
// and the new default comment is appended on a new line (amendment).
// If the default comment did not change (old == new), the user's comment is kept as-is.
func mergeComment(oldComment, newComment, currentComment string) string {
	merged, _ := mergeCommentWithLevels(oldComment, newComment, currentComment, nil, nil)
	return merged
}

func mergeCommentWithLevels(oldComment, newComment, currentComment string, newLevels, currentLevels []int) (string, []int) {
	if oldComment == newComment || currentComment == newComment {
		// The default is unchanged or both versions converged — preserve current.
		return currentComment, currentLevels
	}
	// Default changed.
	if currentComment == oldComment {
		// User didn't touch the comment — apply the new default.
		return newComment, newLevels
	}
	// Both default and user changed the comment — amend: keep user's, append new default.
	if currentComment == "" {
		return newComment, newLevels
	}
	if newComment == "" {
		return currentComment, currentLevels
	}
	merged := currentComment + "\n" + newComment
	if len(currentLevels) == 0 && len(newLevels) == 0 {
		return merged, nil
	}
	curLines := strings.Count(currentComment, "\n") + 1
	newLines := strings.Count(newComment, "\n") + 1
	combined := make([]int, 0, curLines+newLines)
	for i := range curLines {
		combined = append(combined, levelAt(currentLevels, i))
	}
	for i := range newLines {
		combined = append(combined, levelAt(newLevels, i))
	}
	return merged, combined
}

// mergeNodeComments applies three-way comment merging to all comment fields of a node,
// keeping out-of-band comment indentation levels synchronized.
func (mc *mergeContext) mergeNodeComments(oldNode, newNode, currentNode, resultNode *yaml.Node) {
	head, headLvls := mergeCommentWithLevels(
		oldNode.HeadComment,
		newNode.HeadComment,
		currentNode.HeadComment,
		mc.newLevels.get(newNode, slotHead),
		mc.currentLevels.get(currentNode, slotHead),
	)
	resultNode.HeadComment = head
	mc.resultLevels.set(resultNode, slotHead, headLvls)

	resultNode.LineComment = mergeComment(oldNode.LineComment, newNode.LineComment, currentNode.LineComment)

	foot, footLvls := mergeCommentWithLevels(
		oldNode.FootComment,
		newNode.FootComment,
		currentNode.FootComment,
		mc.newLevels.get(newNode, slotFoot),
		mc.currentLevels.get(currentNode, slotFoot),
	)
	resultNode.FootComment = foot
	mc.resultLevels.set(resultNode, slotFoot, footLvls)
}

func levelAt(levels []int, idx int) int {
	if idx < len(levels) {
		return levels[idx]
	}
	return -1
}
