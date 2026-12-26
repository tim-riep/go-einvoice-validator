// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"math"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// defaultGCPercent applies without --gc-percent and GOGC. Each check allocates
// a lot for a short time; Go's own default of 100 spends about a third of the
// CPU time on garbage collection to save a few hundred MB.
const defaultGCPercent = 400

const gcOff = -1

// tuneGC sets up the garbage collector: options come before the environment
// variables of the Go runtime, which has applied those already.
func (o *options) tuneGC() {
	if o.memoryLimit > 0 {
		debug.SetMemoryLimit(o.memoryLimit)
	}
	switch {
	case o.gcPercent != 0:
		debug.SetGCPercent(o.gcPercent)
	case os.Getenv("GOGC") == "":
		debug.SetGCPercent(defaultGCPercent)
	}
}

// checkGC refuses to turn garbage collection off without a memory limit: the
// memory would grow until the system runs out of it.
func (o *options) checkGC() error {
	if limit := os.Getenv("GOMEMLIMIT"); o.gcPercent == gcOff && o.memoryLimit == 0 && (limit == "" || limit == "off") {
		return errors.New("--gc-percent off needs a --memory-limit")
	}
	return nil
}

func parseGCPercent(v string, p *int) error {
	if v == "off" {
		*p = gcOff
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 {
		return errors.New("must be a positive number or off")
	}
	*p = int(n)
	return nil
}

// parseSize parses a size with a unit as in GOMEMLIMIT, such as 512MiB.
func parseSize(v string, p *int64) error {
	for shift, unit := range map[int]string{10: "KiB", 20: "MiB", 30: "GiB", 40: "TiB"} {
		digits, ok := strings.CutSuffix(v, unit)
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || n < 1 || n > math.MaxInt64>>shift {
			break
		}
		*p = n << shift
		return nil
	}
	return errors.New("must be a size like 512MiB or 2GiB")
}
