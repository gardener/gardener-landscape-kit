// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

// document represents a single parsed YAML document in a multi-document stream (either a manifest or a comment-only document).
type document struct {
	key           string
	typeKey       string
	isCommentOnly bool
	node          *yaml.Node
	commentText   string
	levels        *commentLevels
}

// documentStream holds the ordered documents of a YAML file along with an O(1) lookup index by key.
type documentStream struct {
	docs                []*document
	byKey               map[string]*document
	hasLeadingSeparator bool
}

func newDocumentStream() *documentStream {
	return &documentStream{
		byKey: make(map[string]*document),
	}
}

func (ds *documentStream) add(doc *document, counts map[string]int) {
	baseKey := doc.key
	counts[baseKey]++
	if counts[baseKey] > 1 {
		doc.key = fmt.Sprintf("%s#%d", baseKey, counts[baseKey])
	}
	ds.docs = append(ds.docs, doc)
	ds.byKey[doc.key] = doc
}

func (ds *documentStream) get(key string) (*document, bool) {
	doc, ok := ds.byKey[key]
	return doc, ok
}

func (ds *documentStream) nonCommentDocs() []*document {
	var out []*document
	for _, doc := range ds.docs {
		if !doc.isCommentOnly {
			out = append(out, doc)
		}
	}
	return out
}

func (ds *documentStream) renameKey(doc *document, newKey string) {
	delete(ds.byKey, doc.key)
	doc.key = newKey
	ds.byKey[newKey] = doc
}

// parseDocumentStream decodes a multi-document YAML byte stream using a single YAML 1.2 stream parser.
// It validates the full stream first to locate scalar line spans (preventing false splits inside block/quoted scalars),
// splits at all YAML document boundaries ("---" / "..."), and decodes every chunk with yaml.NewLoader + unique-key checks.
func parseDocumentStream(src []byte) (*documentStream, error) {
	ds := newDocumentStream()
	if len(bytes.TrimSpace(src)) == 0 {
		return ds, nil
	}

	ds.hasLeadingSeparator = startsWithDocSeparator(src)

	// Full-stream parse validates syntax across the entire input and identifies scalar line spans.
	fullDocs, err := decodeYAMLNodes(src)
	if err != nil {
		return nil, err
	}
	for _, docNode := range fullDocs {
		if err := validateUniqueKeys(docNode); err != nil {
			return nil, err
		}
	}

	lines := bytes.Split(src, []byte("\n"))
	scalarLines := findScalarLines(fullDocs, lines)
	chunks := splitAtDocBoundaries(lines, scalarLines)

	counts := make(map[string]int, len(chunks))
	for _, chunk := range chunks {
		if len(bytes.TrimSpace(chunk)) == 0 {
			continue
		}

		chunkDocs, err := decodeYAMLNodes(chunk)
		if err != nil {
			return nil, err
		}

		if len(chunkDocs) == 0 {
			// Parser-verified: chunk contains zero YAML documents (comments/whitespace only).
			if commentText := extractCommentLines(chunk); commentText != "" {
				ds.add(&document{
					key:           commentText,
					isCommentOnly: true,
					commentText:   commentText,
				}, counts)
			}
			continue
		}

		levels, err := extractCommentLevels(chunk, chunkDocs)
		if err != nil {
			return nil, err
		}

		for _, docNode := range chunkDocs {
			if err := validateUniqueKeys(docNode); err != nil {
				return nil, err
			}
			content := documentContent(docNode)
			if isEmptyNullNode(content) {
				if commentText := collectDocumentComments(docNode); commentText != "" {
					ds.add(&document{
						key:           commentText,
						isCommentOnly: true,
						node:          docNode,
						commentText:   commentText,
						levels:        levels,
					}, counts)
				}
				continue
			}

			key, typeKey := buildDocumentKey(content)
			ds.add(&document{
				key:     key,
				typeKey: typeKey,
				node:    docNode,
				levels:  levels,
			}, counts)
		}
	}

	return ds, nil
}

// splitAtDocBoundaries splits lines on YAML document start ("---") and end ("...") markers
// that are not inside any parsed scalar body. Content following "---" on the same line
// (such as one-line flow YAML or an inline comment) is preserved as the start of the new chunk.
func splitAtDocBoundaries(lines [][]byte, scalarLines map[int]bool) [][]byte {
	var chunks [][]byte
	var cur [][]byte
	flush := func() {
		if len(cur) > 0 {
			chunks = append(chunks, bytes.Join(cur, []byte("\n")))
			cur = nil
		}
	}
	for i, line := range lines {
		// YAML document markers must appear at column 0 (no leading indentation).
		if !scalarLines[i+1] && isYAMLDocBoundary(line) {
			flush()
			if bytes.HasPrefix(line, []byte("---")) {
				if rest := bytes.TrimLeft(line[3:], " \t"); len(bytes.TrimRight(rest, " \t\r")) > 0 {
					cur = append(cur, rest)
				}
			}
			continue
		}
		cur = append(cur, line)
	}
	flush()
	return chunks
}

// startsWithDocSeparator reports whether the first non-blank line of src is a YAML "---" document start marker.
func startsWithDocSeparator(src []byte) bool {
	for line := range bytes.SplitSeq(src, []byte("\n")) {
		if lineIndent(line) < 0 {
			continue
		}
		return bytes.HasPrefix(line, []byte("---")) &&
			(len(line) == 3 || line[3] == ' ' || line[3] == '\t' || line[3] == '\r')
	}
	return false
}

func isEmptyNullNode(node *yaml.Node) bool {
	if node == nil || node.Kind == 0 {
		return true
	}
	return node.Kind == yaml.ScalarNode && node.Tag == "!!null" && node.Value == ""
}

func collectDocumentComments(docNode *yaml.Node) string {
	var parts []string
	appendNonEmpty := func(s string) {
		if s != "" {
			parts = append(parts, s)
		}
	}
	appendNonEmpty(docNode.HeadComment)
	appendNonEmpty(docNode.LineComment)
	appendNonEmpty(docNode.FootComment)
	if len(docNode.Content) > 0 {
		c := docNode.Content[0]
		appendNonEmpty(c.HeadComment)
		appendNonEmpty(c.LineComment)
		appendNonEmpty(c.FootComment)
	}
	return strings.Join(parts, "\n")
}

func extractCommentLines(chunk []byte) string {
	var commentLines []string
	for line := range bytes.SplitSeq(chunk, []byte("\n")) {
		ind := lineIndent(line)
		if ind < 0 {
			continue
		}
		trimmed := bytes.TrimRight(line[ind:], "\r")
		if len(trimmed) > 0 && trimmed[0] == '#' {
			commentLines = append(commentLines, string(trimmed))
		}
	}
	return strings.Join(commentLines, "\n")
}

// buildDocumentKey builds a unique identity key for a YAML document node.
// For Kubernetes manifests, it uses "apiVersion/kind/namespace/name".
// For non-Kubernetes mappings, it hashes the sorted top-level keys with null-byte delimiters.
func buildDocumentKey(content *yaml.Node) (key, typeKey string) {
	if content.Kind != yaml.MappingNode {
		return "non-mapping:" + nodeComparisonKey(content), ""
	}

	apiVersion := mappingValue(content, "apiVersion")
	kind := mappingValue(content, "kind")
	if apiVersion != "" && kind != "" {
		typeKey = apiVersion + "/" + kind
	}

	var name, namespace string
	entries := mappingEntries(content)
	if metaEntry, ok := entries["metadata"]; ok && metaEntry.value.Kind == yaml.MappingNode {
		name = mappingValue(metaEntry.value, "name")
		namespace = mappingValue(metaEntry.value, "namespace")
	}

	if typeKey == "" && namespace == "" && name == "" {
		if len(entries) == 0 {
			return "", ""
		}
		keys := make([]string, 0, len(entries))
		for k := range entries {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var buf bytes.Buffer
		for _, k := range keys {
			buf.WriteString(k)
			buf.WriteByte(0)
		}
		sum := sha256.Sum256(buf.Bytes())
		return fmt.Sprintf("%x", sum), ""
	}

	return typeKey + "/" + namespace + "/" + name, typeKey
}
