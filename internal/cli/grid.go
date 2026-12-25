// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

package cli

import (
	"strings"
	"unicode/utf8"
)

// ANSI colors.
const (
	red   = "31"
	green = "32"
)

type cell struct{ text, color string }

type column struct {
	name     string
	max      int // maximum width
	maxLines int
	center   bool
}

// renderGrid formats rows as a table. Long cells wrap up to the column's
// maximum number of lines.
func renderGrid(cols []column, rows [][]cell, color bool) string {
	widths := make([]int, len(cols))
	for i, c := range cols {
		widths[i] = utf8.RuneCountInString(c.name)
		for _, r := range rows {
			widths[i] = max(widths[i], min(c.max, utf8.RuneCountInString(r[i].text)))
		}
	}
	total := len(cols) + 1
	for _, w := range widths {
		total += w
	}
	rule := strings.Repeat("-", total) + "\n"
	var b strings.Builder
	b.WriteString(rule)
	for i, c := range cols {
		b.WriteString("|" + pad(c.name, widths[i], false))
	}
	b.WriteString("|\n")
	for _, r := range rows {
		lines := 1
		wrapped := make([][]string, len(cols))
		for i, c := range cols {
			wrapped[i] = wrap(r[i].text, widths[i], c.maxLines)
			lines = max(lines, len(wrapped[i]))
		}
		for l := range lines {
			for i, c := range cols {
				t := ""
				if l < len(wrapped[i]) {
					t = wrapped[i][l]
				}
				b.WriteString("|" + colored(pad(t, widths[i], c.center), r[i].color, color))
			}
			b.WriteString("|\n")
		}
	}
	b.WriteString(rule)
	return b.String()
}

func wrap(s string, width, maxLines int) []string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	var lines []string
	for len(r) > 0 {
		n := min(width, len(r))
		if len(lines) == maxLines-1 && len(r) > width {
			return append(lines, string(r[:max(0, width-3)])+"...")
		}
		lines = append(lines, string(r[:n]))
		r = r[n:]
	}
	return lines
}

func pad(s string, width int, center bool) string {
	n := max(0, width-utf8.RuneCountInString(s))
	left := 0
	if center {
		left = n / 2
	}
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", n-left)
}

func colored(s, code string, enabled bool) string {
	if !enabled || code == "" || strings.TrimSpace(s) == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
