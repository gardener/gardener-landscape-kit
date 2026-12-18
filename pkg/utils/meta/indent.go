// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package meta

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v4"
)

type commentSlot uint8

const (
	slotHead commentSlot = iota
	slotFoot
)

type commentKey struct {
	node *yaml.Node
	slot commentSlot
}

// commentLevels stores per-line indentation levels out-of-band for AST HeadComment and FootComment fields.
// A level of -1 means "use the YAML encoder's natural indentation".
type commentLevels struct {
	entries map[commentKey][]int
}

func newCommentLevels() *commentLevels {
	return &commentLevels{entries: make(map[commentKey][]int)}
}

func (cl *commentLevels) get(node *yaml.Node, slot commentSlot) []int {
	if cl == nil || node == nil {
		return nil
	}
	return cl.entries[commentKey{node: node, slot: slot}]
}

func (cl *commentLevels) set(node *yaml.Node, slot commentSlot, levels []int) {
	if cl == nil || node == nil {
		return
	}
	if len(levels) == 0 {
		delete(cl.entries, commentKey{node: node, slot: slot})
		return
	}
	cl.entries[commentKey{node: node, slot: slot}] = levels
}

func (cl *commentLevels) empty() bool {
	return cl == nil || len(cl.entries) == 0
}

// copySubtreeLevels copies all recorded comment levels for nodes reachable from root from src into cl.
func (cl *commentLevels) copySubtree(root *yaml.Node, src *commentLevels) {
	if cl == nil || src.empty() || root == nil {
		return
	}
	walkNodes(root, func(n *yaml.Node) {
		if lvls := src.get(n, slotHead); len(lvls) > 0 {
			cl.set(n, slotHead, lvls)
		}
		if lvls := src.get(n, slotFoot); len(lvls) > 0 {
			cl.set(n, slotFoot, lvls)
		}
	})
}

func walkNodes(node *yaml.Node, fn func(*yaml.Node)) {
	if node == nil {
		return
	}
	fn(node)
	for _, child := range node.Content {
		walkNodes(child, fn)
	}
}

// indentStack maintains strictly increasing column offsets starting at 0.
func nextIndentStack(stack []int, indent int) []int {
	out := make([]int, len(stack))
	copy(out, stack)

	for len(out) > 1 && out[len(out)-1] > indent {
		out = out[:len(out)-1]
	}
	if out[len(out)-1] < indent {
		out = append(out, indent)
	}
	return out
}

func generateNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generating comment sentinel nonce: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// hasStandaloneComments reports whether any node in docs carries a HeadComment or FootComment.
func hasStandaloneComments(docs []*yaml.Node) bool {
	found := false
	for _, doc := range docs {
		walkNodes(doc, func(n *yaml.Node) {
			if n.HeadComment != "" || n.FootComment != "" {
				found = true
			}
		})
		if found {
			return true
		}
	}
	return false
}

// extractCommentLevels computes the original indentation stack level for every HeadComment and FootComment line
// in docs without mutating any node's comment text or scalar values.
func extractCommentLevels(src []byte, docs []*yaml.Node) (*commentLevels, error) {
	levels := newCommentLevels()
	if len(src) == 0 || !hasStandaloneComments(docs) {
		return levels, nil
	}

	nonce, err := generateNonce()
	if err != nil {
		return nil, err
	}

	lines := bytes.Split(src, []byte("\n"))
	scalarLines := findScalarLines(docs, lines)
	tagged := tagSourceCommentLines(lines, scalarLines, nonce)

	taggedDocs, err := decodeYAMLNodes(tagged)
	if err != nil || len(taggedDocs) != len(docs) {
		// Fall back gracefully without levels if tagged re-parse diverges.
		return levels, nil //nolint:nilerr // intentional graceful fallback
	}

	prefix := "#" + nonce + ":"
	for i := range docs {
		collectLevelsFromPair(docs[i], taggedDocs[i], prefix, levels)
	}
	return levels, nil
}

func collectLevelsFromPair(clean, tagged *yaml.Node, prefix string, out *commentLevels) {
	if clean == nil || tagged == nil {
		return
	}
	if clean.HeadComment != "" {
		if lvls := parseTaggedComment(tagged.HeadComment, prefix); len(lvls) > 0 {
			out.set(clean, slotHead, lvls)
		}
	}
	if clean.FootComment != "" {
		if lvls := parseTaggedComment(tagged.FootComment, prefix); len(lvls) > 0 {
			out.set(clean, slotFoot, lvls)
		}
	}
	n := min(len(clean.Content), len(tagged.Content))
	for i := range n {
		collectLevelsFromPair(clean.Content[i], tagged.Content[i], prefix, out)
	}
}

func parseTaggedComment(comment, prefix string) []int {
	lines := strings.Split(comment, "\n")
	levels := make([]int, len(lines))
	anyTagged := false
	for i, line := range lines {
		lvl, _, ok := parseSentinelLine(line, prefix)
		if ok {
			levels[i] = lvl
			anyTagged = true
		} else {
			levels[i] = -1
		}
	}
	if !anyTagged {
		return nil
	}
	return levels
}

// parseSentinelLine strictly parses "#<nonce>:<uint>:#<rest>".
// It never strips the '#' of the original comment.
func parseSentinelLine(line, prefix string) (level int, originalComment string, ok bool) {
	if !strings.HasPrefix(line, prefix) {
		return 0, "", false
	}
	rest := line[len(prefix):]
	colonIdx := strings.IndexByte(rest, ':')
	if colonIdx <= 0 || colonIdx+1 >= len(rest) || rest[colonIdx+1] != '#' {
		return 0, "", false
	}
	n, err := strconv.Atoi(rest[:colonIdx])
	if err != nil || n < 0 {
		return 0, "", false
	}
	return n, rest[colonIdx+1:], true
}

func tagSourceCommentLines(lines [][]byte, scalarLines map[int]bool, nonce string) []byte {
	out := make([][]byte, len(lines))
	stack := []int{0}
	prefix := []byte("#" + nonce + ":")

	for i, line := range lines {
		lineNum := i + 1 // 1-based to match yaml.Node.Line
		if scalarLines[lineNum] {
			out[i] = line
			continue
		}

		indent := lineIndent(line)
		if indent < 0 {
			out[i] = line
			continue
		}
		trimmed := line[indent:]

		if isYAMLDocBoundary(trimmed) {
			stack = []int{0}
			out[i] = line
			continue
		}

		next := nextIndentStack(stack, indent)
		if trimmed[0] == '#' {
			level := len(next) - 1
			out[i] = buildSentinelLine(indent, prefix, level, trimmed)
		} else {
			stack = next
			out[i] = line
		}
	}
	return bytes.Join(out, []byte("\n"))
}

// findScalarLines returns the 1-based line numbers of all continuation/body lines belonging to
// block scalars (| / >) and multiline quoted scalars, so comment tagging never touches scalar data.
func findScalarLines(docs []*yaml.Node, lines [][]byte) map[int]bool {
	result := make(map[int]bool)
	for _, doc := range docs {
		walkNodes(doc, func(n *yaml.Node) {
			if n.Kind != yaml.ScalarNode || n.Line <= 0 || n.Line > len(lines) {
				return
			}
			switch n.Style {
			case yaml.LiteralStyle, yaml.FoldedStyle:
				markBlockScalarLines(n.Line, lines, result)
			case yaml.DoubleQuotedStyle:
				markQuotedScalarLines(n.Line, n.Column, '"', lines, result)
			case yaml.SingleQuotedStyle:
				markQuotedScalarLines(n.Line, n.Column, '\'', lines, result)
			}
		})
	}
	return result
}

func markBlockScalarLines(startLine int, lines [][]byte, out map[int]bool) {
	headerIdx := startLine - 1
	headerLine := lines[headerIdx]
	explicitIndent := 0
	if ind := lineIndent(headerLine); ind >= 0 {
		explicitIndent, _ = parseBlockScalarHeader(headerLine[ind:])
	}
	state := startBlockScalar(headerLine, explicitIndent)
	for i := headerIdx + 1; i < len(lines); i++ {
		ind := lineIndent(lines[i])
		if ind < 0 {
			out[i+1] = true
			continue
		}
		if !state.containsLine(ind) {
			break
		}
		out[i+1] = true
	}
}

func markQuotedScalarLines(startLine, startCol int, quote byte, lines [][]byte, out map[int]bool) {
	lineIdx := startLine - 1
	colIdx := max(startCol-1, 0)
	if lineIdx >= len(lines) || colIdx >= len(lines[lineIdx]) {
		return
	}
	// Advance past the opening quote.
	if lines[lineIdx][colIdx] == quote {
		colIdx++
	}
	for i := lineIdx; i < len(lines); i++ {
		if i > lineIdx {
			out[i+1] = true
			colIdx = 0
		}
		line := lines[i]
		for j := colIdx; j < len(line); j++ {
			if quote == '"' && line[j] == '\\' {
				j++ // skip escaped byte
				continue
			}
			if line[j] == quote {
				if quote == '\'' && j+1 < len(line) && line[j+1] == '\'' {
					j++ // escaped single quote ''
					continue
				}
				return
			}
		}
	}
}

// encodeWithCommentLevels encodes a YAML DocumentNode with 2-space indent and CompactSeqIndent,
// restoring standalone comment indentation levels via an ephemeral per-call sentinel.
func encodeWithCommentLevels(doc *yaml.Node, levels *commentLevels) ([]byte, error) {
	if levels.empty() {
		return encodeYAMLNode(doc)
	}

	nonce, err := generateNonce()
	if err != nil {
		return nil, err
	}
	prefix := "#" + nonce + ":"

	// Snapshot and restore AST comment strings so we never leave sentinels on caller nodes.
	type savedComments struct {
		node       *yaml.Node
		head, foot string
	}
	var saved []savedComments
	walkNodes(doc, func(n *yaml.Node) {
		headLvls := levels.get(n, slotHead)
		footLvls := levels.get(n, slotFoot)
		if len(headLvls) == 0 && len(footLvls) == 0 {
			return
		}
		saved = append(saved, savedComments{node: n, head: n.HeadComment, foot: n.FootComment})
		if len(headLvls) > 0 && n.HeadComment != "" {
			n.HeadComment = applySentinelToComment(n.HeadComment, headLvls, prefix)
		}
		if len(footLvls) > 0 && n.FootComment != "" {
			n.FootComment = applySentinelToComment(n.FootComment, footLvls, prefix)
		}
	})
	defer func() {
		for _, s := range saved {
			s.node.HeadComment = s.head
			s.node.FootComment = s.foot
		}
	}()

	encoded, err := encodeYAMLNode(doc)
	if err != nil {
		return nil, err
	}

	return reindentEncodedComments(encoded, prefix), nil
}

func applySentinelToComment(comment string, levels []int, prefix string) string {
	lines := strings.Split(comment, "\n")
	for i, line := range lines {
		if i < len(levels) && levels[i] >= 0 && strings.HasPrefix(line, "#") {
			lines[i] = prefix + strconv.Itoa(levels[i]) + ":" + line
		}
	}
	return strings.Join(lines, "\n")
}

func reindentEncodedComments(encoded []byte, prefix string) []byte {
	if len(encoded) == 0 {
		return encoded
	}
	lines := bytes.Split(encoded, []byte("\n"))
	stack := []int{0}
	var blockScalar blockScalarState
	prefixBytes := []byte(prefix)

	for i, line := range lines {
		indent := lineIndent(line)
		if indent < 0 {
			continue
		}
		trimmed := line[indent:]

		if blockScalar.containsLine(indent) {
			continue
		}

		next := nextIndentStack(stack, indent)
		if bytes.HasPrefix(trimmed, prefixBytes) {
			if lvl, orig, ok := parseSentinelLine(string(trimmed), prefix); ok {
				if lvl >= len(next) {
					lvl = len(next) - 1
				}
				lines[i] = indentBytes(next[lvl], []byte(orig))
				continue
			}
		}

		if trimmed[0] != '#' {
			stack = next
			if explicitIndent, ok := parseBlockScalarHeader(trimmed); ok {
				blockScalar = startBlockScalar(line, explicitIndent)
			}
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

type blockScalarState struct {
	active        bool
	headerIndent  int
	contentIndent int
}

func startBlockScalar(line []byte, explicitIndent int) blockScalarState {
	headerIndent := effectiveBlockHeaderIndent(line)
	contentIndent := -1
	if explicitIndent > 0 {
		contentIndent = headerIndent + explicitIndent
	}
	return blockScalarState{
		active:        true,
		headerIndent:  headerIndent,
		contentIndent: contentIndent,
	}
}

// containsLine reports whether a non-blank line at indent belongs to the active block scalar.
// When it returns false, the block scalar has ended and active is cleared.
func (b *blockScalarState) containsLine(indent int) bool {
	if !b.active {
		return false
	}
	if b.contentIndent >= 0 {
		if indent >= b.contentIndent {
			return true
		}
		b.active = false
		return false
	}
	if indent <= b.headerIndent {
		b.active = false
		return false
	}
	b.contentIndent = indent
	return true
}

// effectiveBlockHeaderIndent returns the parent block indentation for a line opening a block scalar.
// For sequence items containing a mapping key (e.g. "- object: |" or "- - object: |"), it returns
// the column of the mapping key rather than the leading '-'. For sequence items that are themselves
// block scalars (e.g. "- |" or "- &anchor |"), it returns the column of the owning '-'.
func effectiveBlockHeaderIndent(line []byte) int {
	pos := lineIndent(line)
	if pos < 0 {
		return 0
	}
	for pos < len(line) && line[pos] == '-' && (pos+1 == len(line) || line[pos+1] == ' ' || line[pos+1] == '\t') {
		next := pos + 1
		for next < len(line) && (line[next] == ' ' || line[next] == '\t') {
			next++
		}
		if next >= len(line) {
			break
		}
		if line[next] == '-' && (next+1 == len(line) || line[next+1] == ' ' || line[next+1] == '\t') {
			pos = next
			continue
		}
		if hasMappingColon(line[next:]) {
			return next
		}
		break
	}
	return pos
}

func hasMappingColon(s []byte) bool {
	if idx := bytes.Index(s, []byte(" #")); idx >= 0 {
		s = s[:idx]
	}
	for i, b := range s {
		if b != ':' {
			continue
		}
		if i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t' || s[i+1] == '|' || s[i+1] == '>' || s[i+1] == '\r' {
			return true
		}
	}
	return false
}

// parseBlockScalarHeader reports whether a non-comment YAML line opens a block scalar (| or >),
// and returns any explicit indentation indicator (1-9, or 0 if auto-detected).
func parseBlockScalarHeader(trimmed []byte) (int, bool) {
	// Strip trailing inline comment if any (preceded by space).
	if idx := bytes.Index(trimmed, []byte(" #")); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = bytes.TrimRight(trimmed, " \t\r")
	if len(trimmed) == 0 {
		return 0, false
	}
	// Walk backwards over optional chomping ('-', '+') and indentation ('1'-'9') indicators.
	explicitIndent := 0
	pos := len(trimmed) - 1
	for pos >= 0 && (trimmed[pos] == '-' || trimmed[pos] == '+' || (trimmed[pos] >= '1' && trimmed[pos] <= '9')) {
		if trimmed[pos] >= '1' && trimmed[pos] <= '9' {
			explicitIndent = int(trimmed[pos] - '0')
		}
		pos--
	}
	if pos < 0 || (trimmed[pos] != '|' && trimmed[pos] != '>') {
		return 0, false
	}
	// Indicator must be at start of line or preceded by whitespace or ':'.
	if pos == 0 || trimmed[pos-1] == ' ' || trimmed[pos-1] == '\t' || trimmed[pos-1] == ':' {
		return explicitIndent, true
	}
	return 0, false
}

func isYAMLDocBoundary(trimmed []byte) bool {
	if bytes.HasPrefix(trimmed, []byte("---")) {
		return len(trimmed) == 3 || trimmed[3] == ' ' || trimmed[3] == '\t' || trimmed[3] == '\r'
	}
	if bytes.HasPrefix(trimmed, []byte("...")) {
		return len(trimmed) == 3 || trimmed[3] == ' ' || trimmed[3] == '\t' || trimmed[3] == '\r'
	}
	return false
}

func decodeYAMLNodes(src []byte) ([]*yaml.Node, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(src), yaml.WithUniqueKeys())
	if err != nil {
		return nil, err
	}
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := loader.Load(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		docs = append(docs, &doc)
	}
	return docs, nil
}

func encodeYAMLNode(node *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	defer encoder.Close()
	encoder.SetIndent(2)
	encoder.CompactSeqIndent()
	if err := encoder.Encode(node); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func lineIndent(line []byte) int {
	return bytes.IndexFunc(line, func(r rune) bool { return !unicode.IsSpace(r) })
}

func indentBytes(indent int, content []byte) []byte {
	out := make([]byte, indent+len(content))
	for j := range indent {
		out[j] = ' '
	}
	copy(out[indent:], content)
	return out
}

func buildSentinelLine(indent int, prefix []byte, level int, comment []byte) []byte {
	levelStr := strconv.AppendInt(nil, int64(level), 10)
	out := make([]byte, indent+len(prefix)+len(levelStr)+1+len(comment))
	for j := range indent {
		out[j] = ' '
	}
	n := indent
	n += copy(out[n:], prefix)
	n += copy(out[n:], levelStr)
	out[n] = ':'
	n++
	copy(out[n:], comment)
	return out
}
