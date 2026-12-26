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
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const simple = "../../testdata/simple/"

func runMain(t *testing.T, stdin io.Reader, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var o, e bytes.Buffer
	code = Main(t.Context(), args, stdin, &o, &e)
	return code, o.String(), e.String()
}

func TestExitCodes(t *testing.T) {
	conf := []string{"-s", simple + "scenarios.xml", "-r", simple + "repository"}
	for name, tt := range map[string]struct {
		args  []string
		stdin string
		code  int
	}{
		"help":               {[]string{"-?"}, "", exitOK},
		"version":            {[]string{"--version"}, "", exitOK},
		"nothing":            {nil, "", exitUsage},
		"unknown option":     {append(conf, "--nonsense"), "", exitUsage},
		"missing value":      {[]string{"-s"}, "", exitUsage},
		"no target":          {conf, "", exitConfig},
		"missing target":     {append(conf, "missing.xml"), "", exitConfig},
		"missing scenarios":  {[]string{"-s", "missing.xml", simple + "input/simple.xml"}, "", exitConfig},
		"missing repository": {[]string{"-s", simple + "scenarios.xml", "-r", "missing", simple + "input/simple.xml"}, "", exitConfig},
		"wrong repository":   {[]string{"-s", simple + "scenarios.xml", simple + "input/simple.xml"}, "", exitConfig},
		"default repository": {[]string{"-s", simple + "scenarios-with-relative-paths.xml", simple + "input/simple.xml"}, "", exitOK},
		"valid":              {append(conf, simple+"input/simple.xml", simple+"input/foo.xml"), "", exitOK},
		"directory":          {append(conf, simple+"input"), "", 6},
		"stdin":              {conf, `<foo xmlns="http://validator.kosit.de/test-sample"><content/></foo>`, 1},
		"named":              {[]string{"-s", "a=" + simple + "scenarios.xml", "-r", "a=" + simple + "repository", simple + "input/simple.xml"}, "", exitOK},
		"named without repo": {[]string{"-s", "a=" + simple + "scenarios.xml", simple + "input/simple.xml"}, "", exitConfig},
		"name used twice":    {[]string{"-s", "a=x", "-s", "a=y"}, "", exitUsage},
		"two configurations": {append(conf, "-s", simple+"otherScenarios.xml", simple+"input/simple.xml"), "", exitOK},
	} {
		t.Run(name, func(t *testing.T) {
			args := tt.args
			if len(args) > 1 {
				args = append([]string{"-o", t.TempDir()}, args...)
			}
			code, stdout, stderr := runMain(t, strings.NewReader(tt.stdin), args...)
			if code != tt.code {
				t.Errorf("exit code %d, want %d\n%s\n%s", code, tt.code, stdout, stderr)
			}
		})
	}
}

func TestOutputFiles(t *testing.T) {
	conf := []string{"-s", simple + "scenarios.xml", "-r", simple + "repository", simple + "input/simple.xml"}
	for name, tt := range map[string]struct {
		args  []string
		files string
	}{
		"default":        {nil, "simple-report.xml"},
		"prefix":         {[]string{"--report-prefix", "pre"}, "pre-simple.xml"},
		"postfix":        {[]string{"--report-postfix", "post"}, "simple-post.xml"},
		"both":           {[]string{"--report-prefix=pre", "--report-postfix=post"}, "pre-simple-post.xml"},
		"html and input": {[]string{"-hp", "--serialize-report-input"}, "simple-report.xml simple-reportInput.xml simple.html"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "new", "dir")
			code, stdout, stderr := runMain(t, strings.NewReader(""), append(append([]string{"-o", dir}, tt.args...), conf...)...)
			if code != exitOK {
				t.Fatal(stdout, stderr)
			}
			var names []string
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				names = append(names, e.Name())
			}
			if got := strings.Join(names, " "); got != tt.files {
				t.Errorf("files %q, want %q", got, tt.files)
			}
			if name == "html and input" && !strings.Contains(stdout, "<report") {
				t.Error("report not printed")
			}
		})
	}
}

func TestAssertions(t *testing.T) {
	write := func(test string) string {
		f := filepath.Join(t.TempDir(), "assertions.xml")
		x := `<assertions xmlns="http://www.xoev.de/de/validator/framework/1/assertions"><namespace prefix="r">http://validator.kosit.de/test-report</namespace>
<assertion report-doc="unknown.xml" test="` + test + `">has a report</assertion></assertions>`
		if err := os.WriteFile(f, []byte(x), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	conf := []string{"-s", simple + "scenarios.xml", "-r", simple + "repository", simple + "input/unknown.xml", "-o", t.TempDir(), "-c"}
	// The document is rejected, but that is what the assertion expects.
	if code, stdout, stderr := runMain(t, nil, append(conf, write("/r:report"))...); code != exitOK || !strings.Contains(stdout, "Assertions run: 1, Assertions failed: 0") {
		t.Error(code, stdout, stderr)
	}
	if code, stdout, stderr := runMain(t, nil, append(conf, write("/r:other"))...); code != 1 || !strings.Contains(stderr, "has a report") {
		t.Error(code, stdout, stderr)
	}
	if code, _, _ := runMain(t, nil, append(conf, write("/r:other["))...); code != exitConfig {
		t.Error(code)
	}
}

func TestUnwritableOutputIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "simple-report.xml"), 0o700); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runMain(t, nil, "-s", simple+"scenarios.xml", "-r", simple+"repository", "-o", dir, simple+"input/simple.xml")
	if code != exitConfig {
		t.Error(code, stderr)
	}
}

func TestWrap(t *testing.T) {
	if got := strings.Join(wrap("äbcdefghijkl", 5, 2), "|"); got != "äbcde|fg..." {
		t.Error(got)
	}
	if got := strings.Join(wrap("abcdefghij", 5, 2), "|"); got != "abcde|fghij" {
		t.Error(got)
	}
}
