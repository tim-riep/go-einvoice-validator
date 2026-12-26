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
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tim-riep/go-xslt/engine"
)

const nsXSLT = "http://www.w3.org/1999/XSL/Transform"

// runLimits lifts the step limit of go-xslt: stylesheets come from the
// trusted configuration, the documents can be large, and a run is bounded by
// its context.
var runLimits = engine.Limits{MaxSteps: 1 << 60}

func joinDiagnostics(ds []engine.Diagnostic) string {
	var r []string
	for _, d := range ds {
		if d.Severity == engine.SeverityWarning {
			continue
		}
		s := d.Message
		if d.Code != "" {
			s = d.Code + ": " + s
		}
		if d.Line > 0 {
			s += fmt.Sprintf(" (line %d, column %d)", d.Line, d.Col)
		}
		r = append(r, s)
	}
	return strings.Join(r, "; ")
}

func diagnosticsError(ds []engine.Diagnostic) error {
	if s := joinDiagnostics(ds); s != "" {
		return errors.New(s)
	}
	return nil
}

// parseDocument parses src, which comes from uri ("" if unknown), for use in
// several runs.
func parseDocument(src, uri string) (*engine.Document, error) {
	d, ds := engine.ParseDocument(engine.DocumentRequest{Source: src, SourceURI: uri})
	if d == nil {
		if msg := joinDiagnostics(ds); msg != "" {
			return nil, errors.New(strings.TrimPrefix(msg, "source: "))
		}
		return nil, errors.New("document can not be parsed")
	}
	return d, nil
}

// compileSchema compiles the schemas of req for validating many documents.
func compileSchema(req engine.ValidateRequest) (*engine.Schema, error) {
	s, ds := engine.CompileSchema(req)
	if s == nil {
		if err := diagnosticsError(ds); err != nil {
			return nil, err
		}
		return nil, errors.New("schema can not be compiled")
	}
	return s, nil
}

// stylesheet is a compiled XSLT stylesheet of the repository.
type stylesheet struct {
	compiled *engine.Stylesheet
	security engine.Security
}

// compileStylesheet compiles the stylesheet at href, relative to baseDir. It
// is imported by a wrapper that overrides its xsl:output: the results are
// processed further as trees, so indentation, doctype and output method of the
// stylesheet must not apply.
func compileStylesheet(href, baseDir string, sec engine.Security) (*stylesheet, error) {
	src := `<xsl:stylesheet xmlns:xsl="` + nsXSLT + `" version="3.0">` +
		`<xsl:import href="` + escapeXML(href) + `"/>` +
		`<xsl:output method="xml" version="1.0" encoding="UTF-8" indent="no" omit-xml-declaration="no"` +
		` standalone="omit" doctype-public="" doctype-system="" byte-order-mark="no"/>` +
		`</xsl:stylesheet>`
	return compileSource(src, baseDir, sec)
}

func compileSource(src, baseDir string, sec engine.Security) (*stylesheet, error) {
	c, ds := engine.Compile(engine.Request{Stylesheet: src, BaseDir: baseDir, Security: sec, Limits: runLimits})
	if c == nil {
		if err := diagnosticsError(ds); err != nil {
			return nil, err
		}
		return nil, errors.New("stylesheet can not be compiled")
	}
	return &stylesheet{c, sec}, nil
}

func (s *stylesheet) run(ctx context.Context, req engine.TransformRequest) (engine.Result, error) {
	req.Security = s.security
	req.Limits = runLimits
	res := s.compiled.TransformContext(ctx, req)
	if err := diagnosticsError(res.Diagnostics); err != nil {
		return res, err
	}
	return res, nil
}

// transform runs a stylesheet that may have only one result document.
func (s *stylesheet) transform(ctx context.Context, req engine.TransformRequest) (engine.Result, error) {
	res, err := s.run(ctx, req)
	if err == nil && len(res.SecondaryOutputs) > 0 {
		err = errors.New("xsl:result-document is not allowed")
	}
	return res, err
}

// condition is an XPath expression whose effective boolean value is wanted.
type condition struct {
	expr       string
	namespaces []Namespace
}

// conditions evaluates several XPath expressions on the same document while
// parsing it only once: they are compiled into one stylesheet.
type conditions struct{ sheet *stylesheet }

// xsltPrefix is a prefix that scenario configurations do not use.
const xsltPrefix = "go-einvoice-validator-xsl"

func compileConditions(conds []condition) (*conditions, error) {
	return buildConditions(conds, true)
}

// buildConditions compiles the conditions. With catch, errors become the
// letter E, otherwise they end the evaluation.
func buildConditions(conds []condition, catch bool) (*conditions, error) {
	p := xsltPrefix
	var b strings.Builder
	b.WriteString("<" + p + ":stylesheet xmlns:" + p + `="` + nsXSLT + `" version="3.0">` +
		"<" + p + `:output method="text"/><` + p + `:template match="/">`)
	for _, c := range conds {
		ns := map[string]string{
			"xs":    "http://www.w3.org/2001/XMLSchema",
			"xsi":   "http://www.w3.org/2001/XMLSchema-instance",
			"fn":    "http://www.w3.org/2005/xpath-functions",
			"math":  "http://www.w3.org/2005/xpath-functions/math",
			"map":   "http://www.w3.org/2005/xpath-functions/map",
			"array": "http://www.w3.org/2005/xpath-functions/array",
		}
		for _, n := range c.namespaces {
			ns[n.Prefix] = n.URI
		}
		if catch {
			b.WriteString("<" + p + ":try>")
		}
		b.WriteString("<" + p + ":choose><" + p + ":when")
		for prefix, uri := range ns {
			switch prefix {
			case "xml":
			case "":
				b.WriteString(` xpath-default-namespace="` + escapeXML(uri) + `"`)
			default:
				b.WriteString(" xmlns:" + prefix + `="` + escapeXML(uri) + `"`)
			}
		}
		b.WriteString(` test="` + escapeXML(c.expr) + `">T</` + p + ":when><" + p + ":otherwise>F</" + p + ":otherwise></" + p + ":choose>")
		if catch {
			b.WriteString("<" + p + ":catch>E</" + p + ":catch></" + p + ":try>")
		}
	}
	b.WriteString("</" + p + ":template></" + p + ":stylesheet>")
	s, err := compileSource(b.String(), "", engine.Security{})
	if err != nil {
		return nil, err
	}
	return &conditions{s}, nil
}

// compileCondition is compileConditions for one expression.
func compileCondition(expr string, ns []Namespace) (*conditions, error) {
	if strings.TrimSpace(expr) == "" {
		return nil, errors.New("empty XPath expression")
	}
	conds := []condition{{expr, ns}}
	c, err := compileConditions(conds)
	if err == nil {
		err = staticError(conds)
	}
	if err != nil {
		return nil, fmt.Errorf("can not compile XPath expression %q: %w", expr, err)
	}
	return c, nil
}

// staticError evaluates the conditions once on a document that has nothing to
// do with them. The engine reports unbound prefixes, unknown functions and
// undefined variables only then; other errors depend on the document.
func staticError(conds []condition) error {
	c, err := buildConditions(conds, false)
	if err != nil {
		return err
	}
	res := c.sheet.compiled.Transform(engine.TransformRequest{Source: "<none/>"})
	for _, d := range res.Diagnostics {
		if strings.HasPrefix(d.Code, "XPST") || strings.HasPrefix(d.Message, "unknown function") ||
			strings.HasPrefix(d.Message, "undefined variable") {
			return errors.New(d.Message)
		}
	}
	return nil
}

// eval evaluates the conditions on the source of req. It returns one letter per
// condition: T (true), F (false) or E (error).
func (c *conditions) eval(ctx context.Context, req engine.TransformRequest) (string, error) {
	res, err := c.sheet.transform(ctx, req)
	if err != nil {
		return "", err
	}
	return res.Output, nil
}
