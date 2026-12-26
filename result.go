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
	"strings"

	"github.com/tim-riep/go-xslt/engine"
)

// Recommendation says what to do with a checked document.
type Recommendation string

// Recommendations.
const (
	// Undefined means that the document was not processed correctly.
	Undefined  Recommendation = "UNDEFINED"
	Acceptable Recommendation = "ACCEPTABLE"
	Reject     Recommendation = "REJECT"
)

// CustomFailedAssert is a failed assertion whose error level the scenario
// overrides.
type CustomFailedAssert struct {
	SVRLEntry
	Level string
}

// Result is the outcome of a check.
type Result struct {
	// Report is the report as an XML document; empty when it could not be
	// created.
	Report string
	// Recommendation is the accept recommendation. See also Acceptable.
	Recommendation Recommendation
	// Wellformed says whether the document could be parsed.
	Wellformed bool
	// Input is what the report was created from.
	Input *ReportInput
}

// ProcessingSuccessful reports whether the check ran without technical
// problems and the document is well-formed.
func (r *Result) ProcessingSuccessful() bool { return len(r.Input.ProcessingErrors) == 0 }

// ProcessingErrors returns the errors behind ProcessingSuccessful.
func (r *Result) ProcessingErrors() []string { return r.Input.ProcessingErrors }

// Acceptable reports whether processing was successful and the document is
// recommended for acceptance.
func (r *Result) Acceptable() bool {
	return r.ProcessingSuccessful() && r.Recommendation == Acceptable
}

// SchemaViolations returns the schema errors.
func (r *Result) SchemaViolations() []XMLError { return r.Input.SchemaErrors }

// SchemaValid reports whether the schema validation took place and found no
// errors.
func (r *Result) SchemaValid() bool {
	return r.Input.SchemaChecked && len(r.Input.SchemaErrors) == 0
}

// SchematronResults returns the output of every Schematron validation.
func (r *Result) SchematronResults() []SchematronResult { return r.Input.Schematron }

// FailedAsserts returns the failed assertions of all Schematron validations.
func (r *Result) FailedAsserts() []SVRLEntry {
	var f []SVRLEntry
	for _, s := range r.Input.Schematron {
		f = append(f, s.Output.FailedAsserts()...)
	}
	return f
}

// SchematronValid reports whether every executed Schematron validation has a
// result and no assertion failed. It is also true when none was executed, for
// example because the document is not schema valid.
func (r *Result) SchematronValid() bool {
	for _, s := range r.Input.Schematron {
		if len(s.Output.Entries) == 0 {
			return false
		}
	}
	return len(r.FailedAsserts()) == 0
}

// CustomFailedAsserts returns the failed assertions for which the scenario
// defines a custom level.
func (r *Result) CustomFailedAsserts() []CustomFailedAssert {
	if r.Input.Scenario == nil {
		return nil
	}
	levels := map[string]string{}
	for _, l := range r.Input.Scenario.CustomLevels {
		for _, id := range l.IDs {
			levels[id] = l.Level
		}
	}
	var c []CustomFailedAssert
	for _, f := range r.FailedAsserts() {
		if l, ok := levels[f.ID]; ok {
			c = append(c, CustomFailedAssert{f, l})
		}
	}
	return c
}

// HTML is an XHTML document embedded in a report.
type HTML struct {
	// Type is the value of the attribute data-report-type; may be empty.
	Type    string
	Content string
}

// htmlExtractor writes every embedded XHTML document as a result document. The
// elements lose their prefix, which browsers reading the result as HTML would
// not understand.
const htmlExtractor = `<xsl:stylesheet xmlns:xsl="` + nsXSLT + `" xmlns:h="http://www.w3.org/1999/xhtml" version="3.0" exclude-result-prefixes="#all">
<xsl:output method="text"/>
<xsl:template match="/"><xsl:for-each select="//h:html"><xsl:value-of select="normalize-space(@data-report-type)"/><xsl:text>&#10;</xsl:text>
<xsl:result-document href="{position()}.html" method="xhtml" html-version="5" encoding="UTF-8" indent="no" omit-xml-declaration="yes"><xsl:apply-templates select="." mode="html"/></xsl:result-document>
</xsl:for-each></xsl:template>
<xsl:template match="h:*" mode="html"><xsl:element name="{local-name()}" namespace="http://www.w3.org/1999/xhtml"><xsl:copy-of select="@*"/><xsl:apply-templates mode="html"/></xsl:element></xsl:template>
<xsl:template match="node()" mode="html" priority="-1"><xsl:copy-of select="." copy-namespaces="no"/></xsl:template>
</xsl:stylesheet>`

// ExtractHTML returns the XHTML documents embedded in the report.
func (r *Result) ExtractHTML(ctx context.Context) ([]HTML, error) {
	if r.Report == "" {
		return nil, nil
	}
	s, err := compileSource(htmlExtractor, "", engine.Security{})
	if err != nil {
		return nil, err
	}
	res, err := s.run(ctx, engine.TransformRequest{Source: r.Report})
	if err != nil {
		return nil, err
	}
	types := strings.Split(res.Output, "\n")
	var h []HTML
	for i, o := range res.SecondaryOutputs {
		h = append(h, HTML{Type: types[i], Content: o.Content})
	}
	return h, nil
}

// Conditions are XPath expressions evaluated on reports, as the assertions
// used to test configurations.
type Conditions struct{ c *conditions }

// CompileConditions compiles XPath expressions that share namespace bindings.
func CompileConditions(exprs []string, ns []Namespace) (*Conditions, error) {
	var cs []condition
	for _, e := range exprs {
		if _, err := compileCondition(e, ns); err != nil {
			return nil, err
		}
		cs = append(cs, condition{e, ns})
	}
	c, err := compileConditions(cs)
	if err != nil {
		return nil, err
	}
	return &Conditions{c}, nil
}

// Eval returns the effective boolean value of every expression for the XML
// document doc. An expression that fails counts as false.
func (c *Conditions) Eval(ctx context.Context, doc string) ([]bool, error) {
	s, err := c.c.eval(ctx, engine.TransformRequest{Source: doc})
	if err != nil {
		return nil, err
	}
	r := make([]bool, len(s))
	for i := range s {
		r[i] = s[i] == 'T'
	}
	return r, nil
}
