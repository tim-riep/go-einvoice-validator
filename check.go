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
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tim-riep/go-xslt/engine"

	"github.com/tim-riep/go-einvoice-validator/internal/xsd"
)

// Check checks documents against the scenarios of one or more configurations.
// It is safe for concurrent use.
type Check struct {
	configs   []*Configuration
	scenarios []*scenario
	match     *conditions
	log       *slog.Logger
}

// New creates a Check. With several configurations the scenarios of all of them
// are considered, and the fallback report of the first one is used.
func New(configs ...*Configuration) (*Check, error) {
	if len(configs) == 0 {
		return nil, errors.New("must provide at least one configuration")
	}
	c := &Check{configs: configs, log: slog.New(slog.DiscardHandler)}
	var conds []condition
	for _, cfg := range configs {
		for _, s := range cfg.scenarios {
			c.scenarios = append(c.scenarios, s)
			conds = append(conds, condition{s.def.Match, s.def.Namespaces})
		}
	}
	var err error
	if c.match, err = compileConditions(conds); err != nil {
		return nil, err
	}
	return c, nil
}

// SetLogger sets the logger; by default nothing is logged. It must be called
// before the first check.
func (c *Check) SetLogger(l *slog.Logger) { c.log = l }

// Configurations returns the configurations given to New.
func (c *Check) Configurations() []*Configuration { return c.configs }

// run is the state of one check.
type run struct {
	*Check
	in        *ReportInput
	name      string
	doc       *engine.Document // nil if not well-formed
	report    string
	reportDoc *engine.Document // report as a document
	accept    Recommendation
}

// Check checks a document. Problems, including a cancelled context, are part
// of the result.
func (c *Check) Check(ctx context.Context, input *Input) *Result {
	start := time.Now()
	c.log.Info("checking", "input", input.name)
	r := &run{Check: c, name: input.name, accept: Undefined, in: &ReportInput{
		Engine:            Name + " " + Version(),
		Timestamp:         start,
		DigestAlgorithm:   input.algorithm,
		Hash:              input.hash,
		DocumentReference: input.name,
	}}
	wellformed := r.parse(input.content)
	s := c.configs[0].fallback
	if wellformed {
		s = r.selectScenario(ctx)
	}
	if !s.fallback {
		r.in.Scenario = s.def
		r.validateSchema(ctx, s)
		if r.in.SchemaChecked && len(r.in.SchemaErrors) == 0 {
			r.validateSchematron(ctx, s)
		}
	}
	r.createReport(ctx, s, r.reportInput(ctx))
	r.computeAcceptance(ctx, s, wellformed)
	if err := ctx.Err(); err != nil {
		r.accept = Undefined
		if len(r.in.ProcessingErrors) == 0 {
			r.fail("Check cancelled: " + err.Error())
		}
	}
	c.log.Info("checked", "input", input.name, "recommendation", r.accept, "duration", time.Since(start))
	return &Result{Report: r.report, Recommendation: r.accept, Wellformed: wellformed, Input: r.in}
}

// fail records a processing error.
func (r *run) fail(msg string) {
	r.log.Error(msg, "input", r.name)
	r.in.ProcessingErrors = append(r.in.ProcessingErrors, msg)
}

// parse reads the document once; all steps share the result.
func (r *run) parse(content []byte) bool {
	src, err := decodeXML(content)
	if err == nil && strings.TrimSpace(src) == "" {
		err = errors.New("premature end of file")
	}
	if err == nil {
		r.doc, err = parseDocument(src, r.name)
	}
	if err != nil {
		msg := fmt.Sprintf("Error while reading resource %s: %v", r.name, err)
		r.in.SyntaxErrors = []XMLError{{Message: msg, Severity: SeverityFatal}}
		r.fail(msg)
		return false
	}
	return true
}

// selectScenario returns the one scenario that matches, else the fallback.
func (r *run) selectScenario(ctx context.Context) *scenario {
	fallback := r.configs[0].fallback
	m, err := r.match.eval(ctx, engine.TransformRequest{Document: r.doc})
	if err != nil {
		r.fail("Error selecting scenario: " + err.Error())
		return fallback
	}
	if strings.Contains(m, "E") {
		r.log.Error("error evaluating match expression", "input", r.name)
	}
	switch strings.Count(m, "T") {
	case 0:
		r.log.Info("none of the loaded scenarios matches", "input", r.name)
		return fallback
	case 1:
		s := r.scenarios[strings.Index(m, "T")]
		r.log.Info("scenario identified", "input", r.name, "scenario", s.def.Name)
		return s
	default:
		r.log.Warn("more than one scenario matches", "input", r.name)
		return fallback
	}
}

func (r *run) validateSchema(ctx context.Context, s *scenario) {
	res := s.schema.ValidateContext(ctx, engine.InstanceRequest{Document: r.doc})
	if ctx.Err() != nil {
		r.fail("Error processing schema validation for scenario " + s.def.Name + ": " + ctx.Err().Error())
		return
	}
	r.in.SchemaChecked = true
	for _, d := range res.Diagnostics {
		e := XMLError{Message: d.Message, Severity: SeverityError, Row: d.Line, Column: d.Col}
		if d.Code != "" {
			e.Message = d.Code + ": " + d.Message
		}
		if d.Severity == engine.SeverityWarning {
			r.log.Warn(e.Message, "input", r.name)
			continue
		}
		r.in.SchemaErrors = append(r.in.SchemaErrors, e)
	}
}

func (r *run) validateSchematron(ctx context.Context, s *scenario) {
	for i, x := range s.schematrons {
		res := SchematronResult{Resource: s.def.Schematrons[i].Resource}
		svrl, err := x.transform(ctx, engine.TransformRequest{Document: r.doc, ResultDocument: true})
		if err == nil {
			res.Output, err = readSVRL(svrl.Document)
		}
		if err != nil {
			r.fail(fmt.Sprintf("Error processing schematron validation %s. Error is %v", res.Resource.Name, err))
			res.Output = emptySchematronOutput()
		}
		r.in.Schematron = append(r.in.Schematron, res)
	}
}

// reportInputSchema returns the schema of the report input, compiled once.
var reportInputSchema = sync.OnceValues(func() (*engine.Schema, error) {
	return compileSchema(engine.ValidateRequest{
		Schemas: []string{xsd.CreateReportInput, xsd.Scenarios, xsd.SVRL, xsd.XML}})
})

// reportInput returns the report input as a document. It is checked against its
// schema, which finds Schematron stylesheets whose output the framework does
// not define. If it is not valid, that is recorded as a processing error, which
// the returned document contains. It is nil if there is no such document.
func (r *run) reportInput(ctx context.Context) *engine.Document {
	doc, err := parseDocument(r.in.XML(), "")
	if err == nil {
		err = r.validateReportInput(ctx, doc)
	}
	if err == nil {
		return doc
	}
	r.fail(err.Error())
	if doc, err = parseDocument(r.in.XML(), ""); err != nil {
		r.fail("Can not create final report: " + err.Error())
	}
	return doc
}

func (r *run) validateReportInput(ctx context.Context, doc *engine.Document) error {
	schema, err := reportInputSchema()
	if err != nil {
		return fmt.Errorf("Can not load the schema of the report input: %w", err)
	}
	res := schema.ValidateContext(ctx, engine.InstanceRequest{Document: doc})
	if !res.Valid && ctx.Err() == nil {
		return errors.New("Report input has errors: " + joinDiagnostics(res.Diagnostics))
	}
	return nil
}

func (r *run) createReport(ctx context.Context, s *scenario, input *engine.Document) {
	if input == nil {
		return
	}
	doc := r.doc
	var err error
	if doc == nil {
		w := &xmlWriter{}
		w.elem("error-message", r.in.SyntaxErrors[0].Message)
		doc, err = parseDocument(w.String(), "")
	}
	var report engine.Result
	if err == nil {
		report, err = s.report.transform(ctx, engine.TransformRequest{
			Document: input, OutputAndDocument: true, ParamDocuments: map[string]*engine.Document{"input-document": doc}})
	}
	if err != nil {
		r.fail("Can not create final report: " + err.Error())
		return
	}
	r.report, r.reportDoc = report.Output, report.Document
}

func (r *run) computeAcceptance(ctx context.Context, s *scenario, wellformed bool) {
	if len(r.in.ProcessingErrors) > 0 && wellformed {
		return // not processed correctly, leave it undefined
	}
	r.accept = Reject
	if r.report == "" || !r.in.SchemaChecked || len(r.in.SchemaErrors) > 0 {
		return
	}
	if s.accept != nil {
		v, err := s.accept.eval(ctx, engine.TransformRequest{Document: r.reportDoc})
		if err != nil || v == "E" {
			r.accept = Undefined
			r.fail(fmt.Sprintf("Error evaluating accept recommendation: %s", s.def.AcceptMatch))
			return
		}
		if v == "T" {
			r.accept = Acceptable
		}
		return
	}
	for _, o := range r.in.Schematron {
		if len(o.Output.FailedAsserts()) > 0 {
			return
		}
	}
	r.accept = Acceptable
}
