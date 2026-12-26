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
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"strings"

	validator "github.com/tim-riep/go-einvoice-validator"
)

// assertions are XPath expressions that must be true for the reports of
// certain documents. They serve to test scenario configurations.
type assertions struct {
	docs   []string // distinct report-doc values
	byDoc  map[string][]assertion
	checks map[string]*validator.Conditions
}

type assertion struct {
	Doc  string `xml:"report-doc,attr"`
	Test string `xml:"test,attr"`
	Text string `xml:",chardata"`
}

func loadAssertions(file string) (*assertions, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var x struct {
		XMLName    xml.Name `xml:"http://www.xoev.de/de/validator/framework/1/assertions assertions"`
		Namespaces []struct {
			Prefix string `xml:"prefix,attr"`
			URI    string `xml:",chardata"`
		} `xml:"namespace"`
		Assertions []assertion `xml:"assertion"`
	}
	if err := xml.Unmarshal(b, &x); err != nil {
		return nil, fmt.Errorf("can not read assertions %s: %w", file, err)
	}
	var ns []validator.Namespace
	for _, n := range x.Namespaces {
		ns = append(ns, validator.Namespace{Prefix: n.Prefix, URI: strings.TrimSpace(n.URI)})
	}
	a := &assertions{byDoc: map[string][]assertion{}, checks: map[string]*validator.Conditions{}}
	for _, as := range x.Assertions {
		as.Text = strings.Join(strings.Fields(as.Text), " ")
		if _, ok := a.byDoc[as.Doc]; !ok {
			a.docs = append(a.docs, as.Doc)
		}
		a.byDoc[as.Doc] = append(a.byDoc[as.Doc], as)
	}
	for doc, list := range a.byDoc {
		var exprs []string
		for _, as := range list {
			exprs = append(exprs, as.Test)
		}
		if a.checks[doc], err = validator.CompileConditions(exprs, ns); err != nil {
			return nil, fmt.Errorf("assertions %s: %w", file, err)
		}
	}
	return a, nil
}

// find returns the report-doc value for a document: the exact name first,
// else one that starts with it.
func (a *assertions) find(name string) (string, bool) {
	for _, d := range a.docs {
		if d == name || strings.HasSuffix(name+".xml", d) {
			return d, true
		}
	}
	for _, d := range a.docs {
		if strings.HasPrefix(d, name) {
			return d, true
		}
	}
	return "", false
}

// check returns the number of assertions for the document and the texts of
// those that failed.
func (a *assertions) check(ctx context.Context, name, report string) (n int, failed []string) {
	doc, ok := a.find(name)
	if !ok {
		return 0, nil
	}
	list := a.byDoc[doc]
	ok = false
	var res []bool
	if report != "" {
		var err error
		res, err = a.checks[doc].Eval(ctx, report)
		ok = err == nil
	}
	for i, as := range list {
		if !ok || !res[i] {
			failed = append(failed, as.Text)
		}
	}
	return len(list), failed
}
