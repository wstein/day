// A dayboard entry is one "- " line. Directly below it (blank lines allowed) one fenced code block may follow, indented
// like the content of a list item. check accepts it, rollover moves it with its entry.
package main

import "strings"

const unclosedFence = "Codeblock ist nicht geschlossen"

// indentOf splits a line into its leading spaces (a CRLF line end is dropped) and the rest.
func indentOf(l string) (int, string) {
	l = strings.TrimRight(l, "\r")
	rest := strings.TrimLeft(l, " ")
	return len(l) - len(rest), rest
}

// fenceOpen returns the fence (three or more "`" or "~") that l opens below an entry and its indent (2 to 5 spaces).
func fenceOpen(l string) (fence string, indent int, ok bool) {
	indent, rest := indentOf(l)
	if indent < 2 || indent > 5 || rest == "" || (rest[0] != '`' && rest[0] != '~') {
		return "", 0, false
	}
	info := strings.TrimLeft(rest, rest[:1])
	fence = rest[:len(rest)-len(info)]
	if len(fence) < 3 || (rest[0] == '`' && strings.Contains(info, "`")) {
		return "", 0, false
	}
	return fence, indent, true
}

// fences scans a section body. block holds the lines of complete code blocks below an entry, with the blank lines
// between entry and fence. unclosed holds the opening lines of blocks without a closing fence; skip holds the lines
// such a block swallowed, so that they are not reported one by one.
func fences(lines []string, start, end int) (block, unclosed, skip map[int]bool) {
	block, unclosed, skip = map[int]bool{}, map[int]bool{}, map[int]bool{}
	entry := -1 // index of the entry that may still take a block
	for i := start; i < end; i++ {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			continue
		}
		if strings.HasPrefix(l, "- ") {
			entry = i
			continue
		}
		fence, indent, ok := fenceOpen(l)
		if !ok || entry < 0 {
			entry = -1
			continue
		}
		j, closed := i+1, false
		for ; j < end; j++ {
			n, rest := indentOf(lines[j])
			if strings.TrimSpace(rest) == "" {
				continue
			}
			if n < 2 {
				break
			}
			if tail := strings.TrimLeft(rest, fence[:1]); n <= indent+3 && len(rest)-len(tail) >= len(fence) && strings.TrimSpace(tail) == "" {
				closed = true
				break
			}
		}
		if closed {
			for k := entry + 1; k <= j; k++ {
				block[k] = true
			}
		} else {
			unclosed[i] = true
			for k := i + 1; k < j; k++ {
				skip[k] = true
			}
		}
		entry, i = -1, j
		if !closed {
			i = j - 1 // the line that ended the search is judged on its own
		}
	}
	return
}
