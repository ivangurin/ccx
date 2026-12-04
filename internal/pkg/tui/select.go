// Package tui — a built-in selection menu (arrows/Enter/filter) without an
// external fzf: the single binary is self-sufficient. Without a terminal —
// a numbered fallback (a port of bash-ccx pick_from_list).
package tui

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Item — a menu row: Label is the primary text, Detail the secondary one
// (model/protocol).
type Item struct {
	Label  string
	Detail string
}

// Filter selects items by substring (case-insensitive, over Label and Detail).
func Filter(items []Item, query string) []Item {
	idxs := filterIndexes(items, query)
	out := make([]Item, 0, len(idxs))
	for _, i := range idxs {
		out = append(out, items[i])
	}

	return out
}

// filterIndexes — the ORIGINAL indices of the items matching the query
// (case-insensitive substring over Label and Detail); no query — every
// index. Confirm resolves the cursor through these: rows are no longer
// unique by construction (provider rows carry the name only), so resolving
// a chosen row by item equality would land Enter on the first namesake.
func filterIndexes(items []Item, query string) []int {
	if query == "" {
		idxs := make([]int, len(items))
		for i := range idxs {
			idxs[i] = i
		}

		return idxs
	}
	q := strings.ToLower(query)
	idxs := make([]int, 0, len(items))
	for i, it := range items {
		if strings.Contains(strings.ToLower(it.Label), q) || strings.Contains(strings.ToLower(it.Detail), q) {
			idxs = append(idxs, i)
		}
	}

	return idxs
}

// FallbackSelect — numbered selection without a TUI: enter a number, empty = default.
func FallbackSelect(items []Item, defaultIdx int, in *bufio.Reader, out io.Writer) (int, error) {
	fmt.Fprintln(out, "Choose (Enter = default):")
	for i, it := range items {
		mark := "  "
		if i == defaultIdx {
			mark = "→ "
		}
		detail := ""
		if it.Detail != "" {
			detail = " · " + it.Detail
		}
		fmt.Fprintf(out, "%s%d) %s%s\n", mark, i+1, it.Label, detail)
	}
	for {
		fmt.Fprint(out, "> ")
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return -1, errInterrupted
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return defaultIdx, nil
		}
		var n int
		if _, err := fmt.Sscanf(line, "%d", &n); err == nil && n >= 1 && n <= len(items) {
			return n - 1, nil
		}
		fmt.Fprintf(out, "Enter a number 1..%d\n", len(items))
	}
}
