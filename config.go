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
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tim-riep/go-xslt/engine"
	xsdc "github.com/tim-riep/go-xslt/xsd"

	"github.com/tim-riep/go-einvoice-validator/internal/xsd"
)

// ResolvingMode says which files the schemas and stylesheets of a
// configuration may read. Network access is never allowed.
type ResolvingMode int

const (
	// StrictRelative allows files within the repository only.
	StrictRelative ResolvingMode = iota
	// StrictLocal allows all local files.
	StrictLocal
)

// Option configures Load and Compile.
type Option func(*options)

type options struct {
	repository string
	mode       ResolvingMode
}

// WithRepository sets the directory that resource locations are relative to.
// Load uses the directory of the scenarios file by default, Compile the
// current directory.
func WithRepository(dir string) Option { return func(o *options) { o.repository = dir } }

// WithResolvingMode sets the resolving mode; the default is StrictRelative.
func WithResolvingMode(m ResolvingMode) Option { return func(o *options) { o.mode = m } }

// Configuration is a Definition with all its schemas, stylesheets and
// expressions loaded. It is immutable and safe for concurrent use.
type Configuration struct {
	def       *Definition
	source    []byte
	scenarios []*scenario
	fallback  *scenario
}

// scenario is a ScenarioDefinition ready to run.
type scenario struct {
	def         *ScenarioDefinition
	schema      *engine.Schema
	schematrons []*stylesheet
	report      *stylesheet
	accept      *conditions
	fallback    bool
}

// Load reads a scenarios.xml and everything it refers to.
func Load(file string, opts ...Option) (*Configuration, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	def, err := ParseDefinition(b)
	if err != nil {
		return nil, fmt.Errorf("can not load scenarios from %s: %w", file, err)
	}
	c, err := Compile(def, append([]Option{WithRepository(filepath.Dir(file))}, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("can not load scenarios from %s: %w", file, err)
	}
	c.source = b
	return c, nil
}

// Compile loads everything def refers to. Def must not be modified afterwards.
// An empty Date becomes the current date.
func Compile(def *Definition, opts ...Option) (*Configuration, error) {
	o := options{repository: "."}
	for _, opt := range opts {
		opt(&o)
	}
	repo, err := filepath.Abs(o.repository)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(repo); err != nil {
		return nil, fmt.Errorf("invalid repository: %w", err)
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("invalid repository: %s is not a directory", repo)
	}
	if len(def.Scenarios) == 0 {
		return nil, errors.New("no scenario specified")
	}
	if def.NoScenarioReport.Location == "" {
		return nil, errors.New("no report for documents without scenario specified")
	}
	if def.Date == "" {
		d := *def
		d.Date = time.Now().Format(time.DateOnly)
		def = &d
	}

	l := &loader{dir: repo, sheets: map[string]*stylesheet{}, schemas: map[string]*engine.Schema{}}
	l.security.AllowedDirs = []string{repo}
	l.security.AllowAllFiles = o.mode == StrictLocal
	c := &Configuration{def: def}
	for i := range def.Scenarios {
		s, err := l.scenario(&def.Scenarios[i])
		if err != nil {
			return nil, fmt.Errorf("invalid configuration for scenario %q: %w", def.Scenarios[i].Name, err)
		}
		c.scenarios = append(c.scenarios, s)
	}
	report, err := l.stylesheet(def.NoScenarioReport)
	if err != nil {
		return nil, fmt.Errorf("invalid fallback configuration: %w", err)
	}
	c.fallback = &scenario{def: &ScenarioDefinition{Name: "Fallback-Scenario"}, report: report, fallback: true}
	return c, nil
}

// Definition returns the definition behind the configuration. It must not be
// modified.
func (c *Configuration) Definition() *Definition { return c.def }

// Source returns the scenarios.xml: the loaded file, or for a Definition
// created in code its XML form.
func (c *Configuration) Source() []byte {
	if c.source != nil {
		return c.source
	}
	return []byte(c.def.XML())
}

// loader loads resources of a repository, each only once.
type loader struct {
	dir      string
	security engine.Security
	sheets   map[string]*stylesheet
	schemas  map[string]*engine.Schema
}

func (l *loader) scenario(def *ScenarioDefinition) (*scenario, error) {
	s := &scenario{def: def}
	if _, err := compileCondition(def.Match, def.Namespaces); err != nil {
		return nil, fmt.Errorf("match: %w", err)
	}
	if def.AcceptMatch != "" {
		var err error
		if s.accept, err = compileCondition(def.AcceptMatch, def.Namespaces); err != nil {
			return nil, fmt.Errorf("acceptMatch: %w", err)
		}
	}
	var err error
	if s.schema, err = l.schema(def.Schemas); err != nil {
		return nil, err
	}
	for _, r := range def.Schematrons {
		x, err := l.stylesheet(r.Resource)
		if err != nil {
			return nil, err
		}
		s.schematrons = append(s.schematrons, x)
	}
	if def.Report != nil {
		s.report, err = l.stylesheet(*def.Report)
	} else {
		s.report, err = compileSource(xsd.Identity, "", engine.Security{})
	}
	return s, err
}

// path returns the file a location refers to.
func (l *loader) path(location string) (string, error) {
	u, err := url.Parse(location)
	if err != nil {
		return "", fmt.Errorf("invalid location %q: %w", location, err)
	}
	if u.Scheme != "" && u.Scheme != "file" || u.Host != "" {
		return "", fmt.Errorf("only local artifacts can be resolved, not %s", location)
	}
	p := filepath.FromSlash(u.Path)
	if len(p) > 2 && os.IsPathSeparator(p[0]) && p[2] == ':' {
		p = p[1:] // file:///C:/dir
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(l.dir, p)
	}
	p = filepath.Clean(p)
	if rel, err := filepath.Rel(l.dir, p); !l.security.AllowAllFiles && (err != nil || !filepath.IsLocal(rel)) {
		return "", fmt.Errorf("artifact %s is not within the configured repository %s", p, l.dir)
	}
	return p, nil
}

// relativeURI returns file as a URI reference relative to dir.
func relativeURI(dir, file string) (string, error) {
	rel, err := filepath.Rel(dir, file)
	if err != nil {
		return "", err
	}
	return "./" + (&url.URL{Path: filepath.ToSlash(rel)}).EscapedPath(), nil
}

func (l *loader) stylesheet(r Resource) (*stylesheet, error) {
	p, err := l.path(r.Location)
	if err != nil {
		return nil, err
	}
	if s := l.sheets[p]; s != nil {
		return s, nil
	}
	if _, err := os.Stat(p); err != nil {
		return nil, err
	}
	dir := filepath.Dir(p)
	href, err := relativeURI(dir, p)
	if err != nil {
		return nil, err
	}
	s, err := compileStylesheet(href, dir, l.security)
	if err != nil {
		return nil, fmt.Errorf("can not compile stylesheet %s: %w", r.Location, err)
	}
	l.sheets[p] = s
	return s, nil
}

func (l *loader) schema(rs []Resource) (*engine.Schema, error) {
	if len(rs) == 0 {
		return nil, errors.New("must supply schema for validation")
	}
	var paths []string
	for _, r := range rs {
		p, err := l.path(r.Location)
		if err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	key := strings.Join(paths, "\x00")
	if s := l.schemas[key]; s != nil {
		return s, nil
	}
	baseDir := filepath.Dir(paths[0])
	var sources []string
	var wrapper strings.Builder
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		src, err := decodeXML(b)
		if err != nil {
			return nil, fmt.Errorf("schema %s: %w", p, err)
		}
		root, err := parseNode(src)
		if err != nil {
			return nil, fmt.Errorf("schema %s: %w", p, err)
		}
		sources = append(sources, src)
		href, err := relativeURI(baseDir, p)
		if err != nil {
			return nil, err
		}
		wrapper.WriteString("<xs:import")
		if ns := root.attrValue("targetNamespace"); ns != "" {
			wrapper.WriteString(` namespace="` + escapeXML(ns) + `"`)
		}
		wrapper.WriteString(` schemaLocation="` + escapeXML(href) + `"/>`)
	}
	if len(paths) > 1 {
		// Each schema resolves its imports against its own directory, so they
		// are imported by location instead of being passed as text.
		sources = []string{`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` +
			modulePath + `">` + wrapper.String() + `</xs:schema>`}
	}
	c, ds := xsdc.Compile(xsdc.Request{Schemas: sources, BaseDir: baseDir, Security: l.security})
	err := diagnosticsError(ds)
	if err == nil && c == nil {
		err = errors.New("unknown error")
	}
	if err == nil && len(c.Unresolved()) > 0 {
		err = fmt.Errorf("unresolved references: %v", c.Unresolved())
	}
	var s *engine.Schema
	if err == nil {
		s, err = compileSchema(engine.ValidateRequest{Schemas: sources, BaseDir: baseDir, Security: l.security})
	}
	if err != nil {
		return nil, fmt.Errorf("can not load schema %s: %w", rs[0].Location, err)
	}
	l.schemas[key] = s
	return s, nil
}
