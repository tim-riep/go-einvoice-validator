// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

package validator

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tim-riep/go-xslt/engine"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

func newCheck(t testing.TB, scenarios string) *Check {
	t.Helper()
	cfg, err := Load(scenarios, WithRepository("testdata/simple/repository"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func checkFile(t testing.TB, c *Check, file string) *Result {
	t.Helper()
	in, err := FileInput(file)
	if err != nil {
		t.Fatal(err)
	}
	return c.Check(t.Context(), in)
}

// The expectations are the results of the KoSIT validator 1.6.3.
func TestSimpleScenarios(t *testing.T) {
	c := newCheck(t, "testdata/simple/scenarios.xml")
	tests := []struct {
		file                          string
		wellformed, schema, sch, proc bool
		rec                           Recommendation
	}{
		{"simple.xml", true, true, true, true, Acceptable},
		{"foo.xml", true, true, true, true, Acceptable},
		{"simple-schematron-invalid.xml", true, true, false, true, Acceptable}, // by acceptMatch
		{"foo-schematron-invalid.xml", true, true, false, true, Reject},
		{"foo-custom-level-error.xml", true, true, false, true, Reject},
		{"withManualReject.xml", true, true, true, true, Reject},
		{"simple-schema-invalid.xml", true, false, true, true, Reject},
		{"unknown.xml", true, false, true, true, Reject},
		{"simple-not-wellformed.xml", false, false, true, false, Reject},
		{"no-xml.file", false, false, true, false, Reject},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			r := checkFile(t, c, "testdata/simple/input/"+tt.file)
			if r.Wellformed != tt.wellformed || r.SchemaValid() != tt.schema || r.SchematronValid() != tt.sch ||
				r.ProcessingSuccessful() != tt.proc || r.Recommendation != tt.rec {
				t.Errorf("wellformed %v, schema %v, schematron %v, processing %v, %s; errors %v", r.Wellformed,
					r.SchemaValid(), r.SchematronValid(), r.ProcessingSuccessful(), r.Recommendation, r.ProcessingErrors())
			}
			if r.Acceptable() != (tt.rec == Acceptable) {
				t.Error("Acceptable() contradicts the recommendation")
			}
			if !strings.Contains(r.Report, "This content should be transferred to the result document") {
				t.Error("report incomplete: ", r.Report)
			}
		})
	}
}

func TestResultDetails(t *testing.T) {
	c := newCheck(t, "testdata/simple/scenarios.xml")
	r := checkFile(t, c, "testdata/simple/input/simple.xml")
	out := r.SchematronResults()
	if len(out) != 1 || len(out[0].Output.ActivePatterns()) == 0 || len(out[0].Output.FiredRules()) == 0 {
		t.Errorf("schematron results: %+v", out)
	}
	html, err := r.ExtractHTML(t.Context())
	if err != nil || len(html) != 1 || !strings.Contains(html[0].Content, "<div>some data</div>") {
		t.Errorf("html: %v, %v", html, err)
	}

	r = checkFile(t, c, "testdata/simple/input/foo-schematron-invalid.xml")
	f := r.FailedAsserts()
	if len(f) != 1 || f[0].ID != "content-2" || f[0].Text != "The element inner appears exactly once." || f[0].Location == "" {
		t.Errorf("failed asserts: %+v", f)
	}
	if hash := base64.StdEncoding.EncodeToString(r.Input.Hash); hash != "ldhUU2IqKXbFSyG3cQ1SVcOYSiA+Zr2EzrhRgwWlHQk=" {
		t.Error("hash", hash)
	}

	r = checkFile(t, c, "testdata/simple/input/simple-schema-invalid.xml")
	if v := r.SchemaViolations(); len(v) == 0 || v[0].Row == 0 || v[0].Severity != SeverityError {
		t.Errorf("schema violations: %+v", v)
	}
}

// Report stylesheets see elements by namespace, so prefixed embedded HTML has
// to be rewritten to be usable as an .html file.
func TestExtractHTMLRemovesPrefix(t *testing.T) {
	r := &Result{Report: `<r xmlns:h="http://www.w3.org/1999/xhtml" xmlns:x="urn:x"><h:html data-report-type="report"><h:head><h:title>T</h:title></h:head><h:body><h:p class="a">b <h:b>c</h:b></h:p></h:body></h:html></r>`}
	html, err := r.ExtractHTML(t.Context())
	if err != nil || len(html) != 1 {
		t.Fatal(html, err)
	}
	if c := html[0].Content; html[0].Type != "report" || !strings.Contains(c, `<p class="a">b <b>c</b></p>`) || strings.Contains(c, "h:") || strings.Contains(c, "urn:x") {
		t.Errorf("%+v", html[0])
	}
}

func TestSchematronError(t *testing.T) {
	c := newCheck(t, "testdata/simple/scenarios-with-errors.xml")
	r := checkFile(t, c, "testdata/simple/input/simple.xml")
	if r.ProcessingSuccessful() || r.Acceptable() || r.Recommendation != Undefined || r.Report == "" {
		t.Errorf("%s, errors %v", r.Recommendation, r.ProcessingErrors())
	}
}

func TestRuntimeError(t *testing.T) {
	cfg, err := Load("testdata/invalid/xslt-runtime-error/scenarios-with-xslt-runtime-error.xml",
		WithRepository("testdata/invalid/xslt-runtime-error"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := checkFile(t, c, "testdata/invalid/xslt-runtime-error/input/simple-xslt-runtime-error.xml")
	if r.Acceptable() || r.ProcessingSuccessful() {
		t.Errorf("%s, errors %v", r.Recommendation, r.ProcessingErrors())
	}
}

func TestCustomLevels(t *testing.T) {
	b, err := os.ReadFile("testdata/simple/scenarios.xml")
	if err != nil {
		t.Fatal(err)
	}
	def, err := ParseDefinition(b)
	if err != nil {
		t.Fatal(err)
	}
	for i := range def.Scenarios {
		def.Scenarios[i].CustomLevels = []CustomLevel{{Level: "warning", IDs: []string{"other", "content-2"}}}
	}
	cfg, err := Compile(def, WithRepository("testdata/simple/repository"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := checkFile(t, c, "testdata/simple/input/foo-custom-level-error.xml")
	if a := r.CustomFailedAsserts(); len(a) != 1 || a[0].Level != "warning" || a[0].ID != "content-2" {
		t.Errorf("%+v", a)
	}
	if !strings.Contains(r.Report, "customLevel") {
		t.Error("custom level is not part of the report input")
	}
}

func TestDefaultReport(t *testing.T) {
	def := &Definition{
		Name: "code", Scenarios: []ScenarioDefinition{{
			Name: "simple", Match: "/t:simple", Namespaces: []Namespace{{"t", "http://validator.kosit.de/test-sample"}},
			Schemas: []Resource{{"schema", "simple.xsd"}},
		}},
		NoScenarioReport: Resource{"default", "report.xsl"},
	}
	cfg, err := Compile(def, WithRepository("testdata/simple/repository"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := checkFile(t, c, "testdata/simple/input/simple.xml")
	if !r.Acceptable() || !strings.Contains(r.Report, "createReportInput") {
		t.Errorf("%s %v %s", r.Recommendation, r.ProcessingErrors(), r.Report)
	}
	// The generated definition is itself a valid scenarios.xml.
	if _, err := ParseDefinition(cfg.Source()); err != nil {
		t.Errorf("%v in %s", err, cfg.Source())
	}
}

func TestSeveralConfigurations(t *testing.T) {
	load := func(f string) *Configuration {
		c, err := Load("testdata/simple/"+f, WithRepository("testdata/simple/repository"))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	in, err := FileInput("testdata/simple/input/simple.xml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(load("scenarios.xml"), load("otherScenarios.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if r := c.Check(t.Context(), in); !r.Acceptable() {
		t.Error(r.Recommendation)
	}
	// The same scenario twice is ambiguous: the fallback report is created.
	c, err = New(load("scenarios.xml"), load("scenarios.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if r := c.Check(t.Context(), in); r.Acceptable() || r.Input.Scenario != nil || r.Report == "" {
		t.Error(r.Recommendation, r.Input.Scenario)
	}
	if _, err := New(); err == nil {
		t.Error("New without configuration")
	}
}

func TestVersioning(t *testing.T) {
	for file, ok := range map[string]bool{"base": true, "increment": true, "newfeature": false, "newversion": false} {
		b, err := os.ReadFile("testdata/versioning/scenarios-" + file + ".xml")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseDefinition(b); (err == nil) != ok {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestInvalidConfigurations(t *testing.T) {
	for _, f := range []string{"testdata/invalid/scenarios.xml", "testdata/invalid/scenarios-illforned.xml", "testdata/missing.xml"} {
		if _, err := Load(f, WithRepository("testdata/simple/repository")); err == nil {
			t.Errorf("%s: no error", f)
		}
	}
	valid := func() *Definition {
		return &Definition{Scenarios: []ScenarioDefinition{{Name: "s", Match: "/a", Schemas: []Resource{{"x", "simple.xsd"}}}},
			NoScenarioReport: Resource{"r", "report.xsl"}}
	}
	for name, change := range map[string]func(*Definition){
		"no scenario":        func(d *Definition) { d.Scenarios = nil },
		"no fallback":        func(d *Definition) { d.NoScenarioReport = Resource{} },
		"no schema":          func(d *Definition) { d.Scenarios[0].Schemas = nil },
		"no match":           func(d *Definition) { d.Scenarios[0].Match = "" },
		"wrong match":        func(d *Definition) { d.Scenarios[0].Match = "/a[" },
		"unbound prefix":     func(d *Definition) { d.Scenarios[0].Match = "/x:a" },
		"unknown function":   func(d *Definition) { d.Scenarios[0].Match = "nonsense()" },
		"undefined variable": func(d *Definition) { d.Scenarios[0].AcceptMatch = "$x" },
		"wrong acceptMatch":  func(d *Definition) { d.Scenarios[0].AcceptMatch = ")" },
		"missing schema":     func(d *Definition) { d.Scenarios[0].Schemas[0].Location = "missing.xsd" },
		"schema not XSD":     func(d *Definition) { d.Scenarios[0].Schemas[0].Location = "simple.xsl" },
		"outside repository": func(d *Definition) { d.Scenarios[0].Schemas[0].Location = "../../resolving/main.xsd" },
		"remote":             func(d *Definition) { d.NoScenarioReport.Location = "http://localhost/report.xsl" },
	} {
		d := valid()
		change(d)
		if _, err := Compile(d, WithRepository("testdata/simple/repository")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := Compile(valid(), WithRepository("testdata/simple/repository")); err != nil {
		t.Error(err)
	}
}

func TestResolving(t *testing.T) {
	l := func(dir string, all bool) *loader {
		abs, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		x := &loader{dir: abs, sheets: map[string]*stylesheet{}, schemas: map[string]*engine.Schema{}}
		x.security.AllowedDirs = []string{abs}
		x.security.AllowAllFiles = all
		return x
	}
	if _, err := l("testdata/resolving", false).schema([]Resource{{"", "main.xsd"}}); err != nil {
		t.Error("import in the repository:", err)
	}
	if _, err := l("testdata/resolving", false).schema([]Resource{{"", "withRemote.xsd"}}); err == nil {
		t.Error("remote import must fail")
	}
	if _, err := l("testdata/simple", false).schema([]Resource{{"", "../resolving/main.xsd"}}); err == nil {
		t.Error("StrictRelative must not leave the repository")
	}
	if _, err := l("testdata/simple", true).schema([]Resource{{"", "../resolving/main.xsd"}}); err != nil {
		t.Error("StrictLocal allows local files:", err)
	}
	// Schemas of different directories in one scenario.
	if _, err := l("testdata", false).schema([]Resource{{"", "resolving/resources/reference.xsd"}, {"", "simple/repository/simple.xsd"}}); err != nil {
		t.Error("two schemas:", err)
	}
}

func TestEvilStylesheets(t *testing.T) {
	dir, err := filepath.Abs("testdata/evil")
	if err != nil {
		t.Fatal(err)
	}
	l := &loader{dir: dir, sheets: map[string]*stylesheet{}}
	l.security.AllowedDirs = []string{dir}
	for _, f := range []string{"evil1.xsl", "evil2.xsl", "evil3.xsl", "evil4.xsl", "evil5.xsl"} {
		s, err := l.stylesheet(Resource{f, f})
		if err != nil {
			continue // refused when loading
		}
		req := engine.TransformRequest{Source: `<a/>`}
		if out, err := s.transform(t.Context(), req); err == nil {
			t.Errorf("%s: no error, result %s", f, out.Output)
		}
	}
	c := newCheck(t, "testdata/simple/scenarios.xml")
	r := checkFile(t, c, "testdata/evil/xxe.xml")
	if r.Wellformed || r.Acceptable() || !strings.Contains(r.ProcessingErrors()[0], "DOCTYPE") {
		t.Errorf("xxe: %v", r.ProcessingErrors())
	}
}

func TestEncodings(t *testing.T) {
	const body = `<simple xmlns="http://validator.kosit.de/test-sample"><inner>Prüfung 'ß' &amp; "x"</inner><content/></simple>`
	latin1, err := charmap.ISO8859_1.NewEncoder().Bytes([]byte(`<?xml version="1.0" encoding="ISO-8859-1"?>` + body))
	if err != nil {
		t.Fatal(err)
	}
	utf16, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(`<?xml version="1.0" encoding="UTF-16"?>` + body))
	if err != nil {
		t.Fatal(err)
	}
	c := newCheck(t, "testdata/simple/scenarios.xml")
	for name, tt := range map[string]struct {
		doc []byte
		ok  bool
	}{
		"utf-8":            {[]byte(body), true},
		"utf-8 with bom":   {append([]byte("\xEF\xBB\xBF"), body...), true},
		"iso-8859-1":       {latin1, true},
		"utf-16":           {utf16, true},
		"undeclared latin": {bytes.Replace([]byte(body), []byte("ü"), []byte{0xFC}, 1), false},
		"unknown encoding": {[]byte(`<?xml version="1.0" encoding="nonsense"?>` + body), false},
		"empty":            {nil, false},
		"unbound prefix":   {[]byte(`<x:a/>`), false},
		"same attribute":   {[]byte(`<a b="1" b="2"/>`), false},
		"two roots":        {[]byte(`<a/><b/>`), false},
	} {
		in, err := NewInput(tt.doc, name)
		if err != nil {
			t.Fatal(err)
		}
		r := c.Check(t.Context(), in)
		if r.Acceptable() != tt.ok || r.Wellformed != tt.ok {
			t.Errorf("%s: %s %v", name, r.Recommendation, r.ProcessingErrors())
		}
		if tt.ok && !strings.Contains(r.Report, "Prüfung 'ß'") {
			t.Errorf("%s: characters lost: %s", name, r.Report)
		}
	}
}

func TestInput(t *testing.T) {
	if _, err := NewInput([]byte("x"), " "); err == nil {
		t.Error("empty name")
	}
	if _, err := NewInputDigest([]byte("x"), "x", "SHA-9"); err == nil {
		t.Error("unknown digest")
	}
	in, err := NewInputDigest([]byte("abc"), `C:\dir\my.file.xml`, "SHA-1")
	if err != nil {
		t.Fatal(err)
	}
	if in.BaseName() != "my.file" || len(in.Hash()) != 20 {
		t.Error(in.BaseName(), in.Hash())
	}
}

func TestCancelled(t *testing.T) {
	c := newCheck(t, "testdata/simple/scenarios.xml")
	in, err := FileInput("testdata/simple/input/simple.xml")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := c.Check(ctx, in); r.Acceptable() || r.ProcessingSuccessful() || r.Recommendation != Undefined {
		t.Error(r.Recommendation, r.ProcessingErrors())
	}
}

func TestConcurrentUse(t *testing.T) {
	c := newCheck(t, "testdata/simple/scenarios.xml")
	in, err := FileInput("testdata/simple/input/simple.xml")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if r := c.Check(t.Context(), in); !r.Acceptable() {
				t.Error(r.ProcessingErrors())
			}
		})
	}
	wg.Wait()
}

func TestSVRLIsReducedToSchema(t *testing.T) {
	d, err := parseDocument(`<svrl:schematron-output xmlns:svrl="http://purl.oclc.org/dsdl/svrl" title="T" extra="x"><svrl:unknown/>
<svrl:failed-assert id=" a " location="/" test="1" unknown="y"><svrl:text>  some <svrl:emph>rich</svrl:emph> <b xmlns="urn:b">text</b></svrl:text>
<svrl:diagnostic-reference diagnostic="d"><svrl:text>diag</svrl:text></svrl:diagnostic-reference></svrl:failed-assert></svrl:schematron-output>`, "")
	if err != nil {
		t.Fatal(err)
	}
	o, err := readSVRL(d)
	if err != nil {
		t.Fatal(err)
	}
	if f := o.FailedAsserts(); len(f) != 1 || f[0].ID != "a" || f[0].Text != "some rich text" {
		t.Errorf("%+v", f)
	}
	w := &xmlWriter{}
	w.node(o.root)
	s := w.String()
	if strings.Contains(s, "unknown") || strings.Contains(s, "extra") || !strings.Contains(s, `<b xmlns="urn:b">text</b>`) ||
		strings.Index(s, "diagnostic-reference") > strings.Index(s, "rich") {
		t.Error(s)
	}
}

func TestEscapeXML(t *testing.T) {
	for in, want := range map[string]string{
		"":                           "",
		"plain äöü €":                "plain äöü €",
		`<a b="c">&</a>`:             "&lt;a b=&quot;c&quot;&gt;&amp;&lt;/a&gt;",
		"1\t2\n3\r4":                 "1&#9;2&#10;3&#13;4",
		"\x00a\uFFFEb\uFFFF":         "\uFFFDa\uFFFDb\uFFFD",
		"\uFFFD kept, \xff\xfe, end": "\uFFFD kept, \uFFFD\uFFFD, end",
		"ü\xc3":                      "ü\uFFFD",
	} {
		if got := escapeXML(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
