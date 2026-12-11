// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"fmt"

	configv1alpha1 "github.com/gardener/gardener-landscape-kit/pkg/apis/config/v1alpha1"
)

// manifestDiff holds the three parsed document streams used in a three-way merge.
type manifestDiff struct {
	oldDefault, newDefault, current *documentStream
}

// ThreeWayMergeManifest creates or updates a manifest based on a given YAML object.
// It performs a three-way merge between the old default template, the new default template, and the current user-modified version.
// It preserves user modifications while applying updates from the new default template.
// Current document and mapping-key order is preserved; new default entries are appended.
func ThreeWayMergeManifest(oldDefaultYaml, newDefaultYaml, currentYaml []byte, mode configv1alpha1.MergeMode) ([]byte, error) {
	diff, err := newManifestDiff(oldDefaultYaml, newDefaultYaml, currentYaml)
	if err != nil {
		return nil, err
	}

	var output []byte
	leadingSep := diff.current.hasLeadingSeparator
	if len(diff.current.docs) == 0 {
		leadingSep = diff.newDefault.hasLeadingSeparator
	}

	for _, currentDoc := range diff.current.docs {
		if currentDoc.isCommentOnly {
			output = addWithSeparator(output, []byte(currentDoc.commentText), leadingSep)
			continue
		}

		newDoc, existsInNew := diff.newDefault.get(currentDoc.key)
		oldDoc, existedInOld := diff.oldDefault.get(currentDoc.key)
		if !existsInNew && existedInOld {
			// Document was removed by the new default — drop it.
			continue
		}

		merged, err := mergeDocument(oldDoc, newDoc, currentDoc, mode)
		if err != nil {
			return nil, err
		}
		output = addWithSeparator(output, merged, leadingSep)
	}

	for _, newDoc := range collectAppendix(diff) {
		if newDoc.isCommentOnly {
			output = addWithSeparator(output, []byte(newDoc.commentText), leadingSep)
			continue
		}
		// Applying mergeDocument with only the new document ensures consistent formatting (idempotency).
		merged, err := mergeDocument(nil, newDoc, nil, mode)
		if err != nil {
			return nil, err
		}
		output = addWithSeparator(output, merged, leadingSep)
	}

	// Ensure output ends with a newline for readability.
	if len(output) > 0 && output[len(output)-1] != '\n' {
		output = append(output, '\n')
	}
	return output, nil
}

func newManifestDiff(oldDefaultYaml, newDefaultYaml, currentYaml []byte) (*manifestDiff, error) {
	md := &manifestDiff{}
	var err error
	if md.oldDefault, err = parseDocumentStream(oldDefaultYaml); err != nil {
		return nil, fmt.Errorf("parsing oldDefault file for manifest diff failed: %w", err)
	}
	if md.newDefault, err = parseDocumentStream(newDefaultYaml); err != nil {
		return nil, fmt.Errorf("parsing newDefault file for manifest diff failed: %w", err)
	}
	if md.current, err = parseDocumentStream(currentYaml); err != nil {
		return nil, fmt.Errorf("parsing current file for manifest diff failed: %w", err)
	}

	// Handle single manifest files with different names/namespaces.
	md.normalizeSingleManifestKeys()

	return md, nil
}

// normalizeSingleManifestKeys handles the case where all three files contain a single manifest
// of the same type (apiVersion/kind). In this case, even if name/namespace differ,
// we normalize the keys so they match for merging. This allows users to rename resources
// while still receiving GLK updates.
func (md *manifestDiff) normalizeSingleManifestKeys() {
	oldDocs := md.oldDefault.nonCommentDocs()
	newDocs := md.newDefault.nonCommentDocs()
	currentDocs := md.current.nonCommentDocs()
	if len(oldDocs) != 1 || len(newDocs) != 1 || len(currentDocs) != 1 {
		return
	}

	oldDoc, newDoc, currentDoc := oldDocs[0], newDocs[0], currentDocs[0]
	if oldDoc.typeKey != "" && oldDoc.typeKey == newDoc.typeKey && oldDoc.typeKey == currentDoc.typeKey {
		normalizedKey := oldDoc.typeKey + "/*/normalized"
		md.oldDefault.renameKey(oldDoc, normalizedKey)
		md.newDefault.renameKey(newDoc, normalizedKey)
		md.current.renameKey(currentDoc, normalizedKey)
	}
}

func addWithSeparator(output, content []byte, leadingSeparator bool) []byte {
	if len(output) == 0 {
		if leadingSeparator {
			output = append(output, []byte("---\n")...)
		}
		return append(output, content...)
	}
	if output[len(output)-1] != '\n' {
		output = append(output, '\n')
	}
	output = append(output, []byte("---\n")...)
	return append(output, content...)
}

// collectAppendix gathers new default documents that are neither in current nor in oldDefault.
func collectAppendix(diff *manifestDiff) []*document {
	var appendix []*document
	for _, doc := range diff.newDefault.docs {
		_, isIncludedInCurrent := diff.current.get(doc.key)
		_, isIncludedInOldDefault := diff.oldDefault.get(doc.key)
		if !isIncludedInCurrent && !isIncludedInOldDefault {
			appendix = append(appendix, doc)
		}
	}
	return appendix
}
