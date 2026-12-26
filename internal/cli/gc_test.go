// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"math"
	"runtime/debug"
	"testing"
)

func TestGCOptions(t *testing.T) {
	oldPercent, oldLimit := debug.SetGCPercent(100), debug.SetMemoryLimit(-1)
	defer func() { debug.SetGCPercent(oldPercent); debug.SetMemoryLimit(oldLimit) }()

	for name, tt := range map[string]struct {
		args          []string
		gogc, goLimit string
		percent       int // 0: the options are refused
		limit         int64
	}{
		"default":               {nil, "", "", defaultGCPercent, math.MaxInt64},
		"environment":           {nil, "150", "", 100, math.MaxInt64}, // left to the runtime
		"percent":               {[]string{"--gc-percent", "800"}, "", "", 800, math.MaxInt64},
		"percent over GOGC":     {[]string{"--gc-percent=50"}, "150", "", 50, math.MaxInt64},
		"limit":                 {[]string{"--memory-limit", "2GiB"}, "", "", defaultGCPercent, 2 << 30},
		"off with limit":        {[]string{"--gc-percent", "off", "--memory-limit=512MiB"}, "", "", -1, 512 << 20},
		"off with GOMEMLIMIT":   {[]string{"--gc-percent", "off"}, "", "1GiB", -1, math.MaxInt64},
		"off without limit":     {[]string{"--gc-percent", "off"}, "", "", 0, 0},
		"off, GOMEMLIMIT off":   {[]string{"--gc-percent", "off"}, "", "off", 0, 0},
		"zero percent":          {[]string{"--gc-percent", "0"}, "", "", 0, 0},
		"negative percent":      {[]string{"--gc-percent", "-1"}, "", "", 0, 0},
		"percent not a number":  {[]string{"--gc-percent", "much"}, "", "", 0, 0},
		"percent too large":     {[]string{"--gc-percent", "4294967396"}, "", "", 0, 0},
		"limit without unit":    {[]string{"--memory-limit", "512"}, "", "", 0, 0},
		"limit with wrong unit": {[]string{"--memory-limit", "2GB"}, "", "", 0, 0},
		"limit zero":            {[]string{"--memory-limit", "0MiB"}, "", "", 0, 0},
		"limit too large":       {[]string{"--memory-limit", "9000000000TiB"}, "", "", 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GOGC", tt.gogc)
			t.Setenv("GOMEMLIMIT", tt.goLimit)
			debug.SetGCPercent(100)
			debug.SetMemoryLimit(math.MaxInt64)
			o, err := parseOptions(append([]string{"-s", "x"}, tt.args...))
			if (err != nil) != (tt.percent == 0) {
				t.Fatalf("error %v", err)
			}
			if err != nil {
				return
			}
			o.tuneGC()
			if p, l := debug.SetGCPercent(100), debug.SetMemoryLimit(-1); p != tt.percent || l != tt.limit {
				t.Errorf("percent %d, limit %d, want %d, %d", p, l, tt.percent, tt.limit)
			}
		})
	}
}
