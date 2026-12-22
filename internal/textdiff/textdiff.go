// Package textdiff renders the preview diff of a rewritten file.
package textdiff

import (
	"fmt"
	"strings"
)

type diffOp struct {
	kind string // " ", "-", "+"
	text string
	old  int // 0-based index into original lines, -1 for '+'
	new  int // 0-based index into rewritten lines, -1 for '-'
}

// Unified renders a minimal unified diff (3 lines of context) between
// the original and rewritten contents of one file. It is a preview aid
// only: the authoritative rewritten bytes are reuse.Result.Files, applied
// through the -overlay. Trimming the common prefix/suffix first keeps the
// LCS table small; a middle section too large for the table is emitted as
// a plain delete/add block, which is still a correct diff.
func Unified(path string, orig, rewritten []byte) string {
	a := splitLines(string(orig))
	b := splitLines(string(rewritten))
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix &&
		a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	aMid := a[prefix : len(a)-suffix]
	bMid := b[prefix : len(b)-suffix]
	midOps := diffOps(aMid, bMid, prefix, len(a)-suffix, len(b)-suffix)

	const ctx = 3
	// Re-attach up to ctx context lines on each side of the middle section
	// so hunks carry the usual unified-diff context instead of starting
	// bare at the first changed line.
	var ops []diffOp
	preStart := prefix - ctx
	if preStart < 0 {
		preStart = 0
	}
	for i := preStart; i < prefix; i++ {
		ops = append(ops, diffOp{kind: " ", text: a[i], old: i, new: i})
	}
	ops = append(ops, midOps...)
	delta := len(b) - len(a)
	sufEnd := len(a) - suffix + ctx
	if sufEnd > len(a) {
		sufEnd = len(a)
	}
	for i := len(a) - suffix; i < sufEnd; i++ {
		ops = append(ops, diffOp{kind: " ", text: a[i], old: i, new: i + delta})
	}
	var sb strings.Builder
	oldLabel, newLabel := "a/"+path, "b/"+path
	if strings.HasPrefix(path, "/") {
		oldLabel, newLabel = path, path+" (alloy rewritten)"
	}
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", oldLabel, newLabel)

	// Indices of changed ops, grouped into hunks whose context windows
	// (ctx lines on each side) do not leave a gap of plain context.
	changes := []int{}
	for i, op := range ops {
		if op.kind != " " {
			changes = append(changes, i)
		}
	}
	for ci := 0; ci < len(changes); {
		first := changes[ci]
		last := first
		cj := ci
		for cj+1 < len(changes) {
			next := changes[cj+1]
			// Context ops strictly between last and next:
			if next-last-1 > 2*ctx {
				break
			}
			last = next
			cj++
		}
		start := first - ctx
		if start < 0 {
			start = 0
		}
		end := last + ctx + 1
		if end > len(ops) {
			end = len(ops)
		}
		writeHunk(&sb, ops[start:end])
		ci = cj + 1
	}
	return sb.String()
}

func writeHunk(sb *strings.Builder, hunk []diffOp) {
	oldCount, newCount := 0, 0
	firstOld, firstNew := -1, -1
	for _, op := range hunk {
		if op.kind != "+" {
			oldCount++
			if firstOld < 0 {
				firstOld = op.old
			}
		}
		if op.kind != "-" {
			newCount++
			if firstNew < 0 {
				firstNew = op.new
			}
		}
	}
	// 1-based starts; a zero-count side points at the line before the hunk.
	oldLine, newLine := firstOld+1, firstNew+1
	if oldCount == 0 {
		oldLine = firstNew // insertion point (0-based count before hunk)
	}
	if newCount == 0 {
		newLine = firstOld
	}
	fmt.Fprintf(sb, "@@ -%d,%d +%d,%d @@\n", oldLine, oldCount, newLine, newCount)
	for _, op := range hunk {
		sb.WriteString(op.kind)
		sb.WriteString(op.text)
		sb.WriteByte('\n')
	}
}

// diffOps returns aligned ops for the middle sections. oldBase/newBase are
// unused placeholders kept for signature clarity; absolute indices derive
// from prefix plus position in the middle sections.
func diffOps(a, b []string, prefix int, oldEnd, newEnd int) []diffOp {
	const maxCells = 4_000_000
	var raw [][2]string
	if len(a) > 0 && len(b) > 0 && int64(len(a))*int64(len(b)) > maxCells {
		for _, l := range a {
			raw = append(raw, [2]string{"-", l})
		}
		for _, l := range b {
			raw = append(raw, [2]string{"+", l})
		}
	} else {
		la, lb := len(a), len(b)
		dp := make([][]int32, la+1)
		for i := range dp {
			dp[i] = make([]int32, lb+1)
		}
		for i := la - 1; i >= 0; i-- {
			for j := lb - 1; j >= 0; j-- {
				if a[i] == b[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < la && j < lb {
			switch {
			case a[i] == b[j]:
				raw = append(raw, [2]string{" ", a[i]})
				i++
				j++
			case dp[i+1][j] >= dp[i][j+1]:
				raw = append(raw, [2]string{"-", a[i]})
				i++
			default:
				raw = append(raw, [2]string{"+", b[j]})
				j++
			}
		}
		for ; i < la; i++ {
			raw = append(raw, [2]string{"-", a[i]})
		}
		for ; j < lb; j++ {
			raw = append(raw, [2]string{"+", b[j]})
		}
	}
	ops := make([]diffOp, 0, len(raw))
	oi, ni := prefix, prefix
	for _, r := range raw {
		op := diffOp{kind: r[0], text: r[1], old: -1, new: -1}
		switch r[0] {
		case " ":
			op.old, op.new = oi, ni
			oi++
			ni++
		case "-":
			op.old = oi
			oi++
		case "+":
			op.new = ni
			ni++
		}
		ops = append(ops, op)
	}
	return ops
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, strings.TrimSuffix(l, "\n"))
	}
	if strings.HasSuffix(s, "\n") && len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
