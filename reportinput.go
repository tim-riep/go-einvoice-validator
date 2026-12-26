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
	"encoding/base64"
	"strconv"
	"time"
)

// Severity of an XMLError.
type Severity string

// Severities.
const (
	SeverityWarning Severity = "SEVERITY_WARNING"
	SeverityError   Severity = "SEVERITY_ERROR"
	SeverityFatal   Severity = "SEVERITY_FATAL_ERROR"
)

// XMLError is a well-formedness or schema error. Row and Column are 1-based; 0
// means unknown.
type XMLError struct {
	Message  string
	Severity Severity
	Row      int
	Column   int
}

func (e XMLError) Error() string {
	if e.Row == 0 {
		return e.Message
	}
	return e.Message + " At row " + strconv.Itoa(e.Row) + " at pos " + strconv.Itoa(e.Column)
}

// SchematronResult is the result of one Schematron validation.
type SchematronResult struct {
	Resource Resource
	Output   *SchematronOutput
}

// ReportInput collects everything found out about a document. Its XML form is
// the source document of the report stylesheets.
type ReportInput struct {
	Engine            string
	Timestamp         time.Time
	DigestAlgorithm   string
	Hash              []byte
	DocumentReference string
	// Scenario is nil when no scenario matched.
	Scenario *ScenarioDefinition
	// SyntaxErrors says why the document is not well-formed.
	SyntaxErrors []XMLError
	// SchemaChecked says whether the schema validation took place; its errors
	// are SchemaErrors.
	SchemaChecked bool
	SchemaErrors  []XMLError
	Schematron    []SchematronResult
	// ProcessingErrors are failures of the validation itself.
	ProcessingErrors []string
}

// XML returns the createReportInput document.
func (r *ReportInput) XML() string {
	w := &xmlWriter{}
	size := 4 << 10
	for _, s := range r.Schematron {
		size += s.Output.size
	}
	w.Grow(size)
	w.start("in:createReportInput", "xmlns:in", nsReportInput, "xmlns:s", nsScenarios, "xmlns:svrl", nsSVRL,
		"frameworkVersion", FrameworkVersion)
	w.start("in:engine")
	w.elem("in:name", r.Engine)
	w.end("in:engine")
	w.elem("in:timestamp", r.Timestamp.Format("2006-01-02T15:04:05.000Z07:00"))
	w.start("in:documentIdentification")
	w.start("in:documentHash")
	w.elem("in:hashAlgorithm", r.DigestAlgorithm)
	w.elem("in:hashValue", base64.StdEncoding.EncodeToString(r.Hash))
	w.end("in:documentHash")
	w.elem("in:documentReference", r.DocumentReference)
	w.end("in:documentIdentification")
	if r.Scenario != nil {
		w.scenario(r.Scenario)
	}
	w.start("in:validationResultsWellformedness")
	w.xmlErrors(r.SyntaxErrors)
	w.end("in:validationResultsWellformedness")
	if r.SchemaChecked && r.Scenario != nil {
		w.start("in:validationResultsXmlSchema")
		for _, s := range r.Scenario.Schemas {
			w.resource(s)
		}
		w.xmlErrors(r.SchemaErrors)
		w.end("in:validationResultsXmlSchema")
	}
	for _, s := range r.Schematron {
		w.start("in:validationResultsSchematron")
		w.resource(s.Resource)
		w.start("in:results")
		w.node(s.Output.root)
		w.end("in:results")
		w.end("in:validationResultsSchematron")
	}
	if len(r.ProcessingErrors) > 0 {
		w.start("in:processingError")
		for _, e := range r.ProcessingErrors {
			w.elem("in:error", e)
		}
		w.end("in:processingError")
	}
	w.end("in:createReportInput")
	return w.String()
}

func (w *xmlWriter) xmlErrors(errs []XMLError) {
	for _, e := range errs {
		w.start("in:xmlSyntaxError")
		w.elem("in:message", normalized(e.Message))
		w.elem("in:severityCode", string(e.Severity))
		if e.Row > 0 {
			w.elem("in:rowNumber", strconv.Itoa(e.Row))
			w.elem("in:columnNumber", strconv.Itoa(e.Column))
		}
		w.end("in:xmlSyntaxError")
	}
}
