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
	"strings"

	"github.com/tim-riep/go-xslt/engine"

	"github.com/tim-riep/go-einvoice-validator/internal/xsd"
)

// Definition describes scenarios; it is the content of a scenarios.xml. Use
// ParseDefinition or Load to read one, or fill it in to configure the validator
// from code.
type Definition struct {
	Name        string
	Author      string
	Date        string // ISO 8601
	Description []DescriptionBlock
	Scenarios   []ScenarioDefinition
	// NoScenarioReport is the stylesheet that creates the report of documents
	// no scenario matches, and of documents that are not well-formed.
	NoScenarioReport Resource
}

// ScenarioDefinition says which documents a scenario applies to and how they
// are checked.
type ScenarioDefinition struct {
	Name        string
	Description []DescriptionBlock
	// Namespaces binds the prefixes Match and AcceptMatch use.
	Namespaces []Namespace
	// Match is the XPath expression that selects the documents.
	Match string
	// Schemas are the XML Schema documents; at least one is required.
	Schemas []Resource
	// Schematrons are Schematron rules compiled to XSLT.
	Schematrons []SchematronResource
	// Report is the stylesheet that creates the report. Nil uses the internal
	// report input as the report.
	Report *Resource
	// CustomLevels overrides the error level of rules in the report.
	CustomLevels []CustomLevel
	// AcceptMatch is an optional XPath expression on the report that decides
	// whether a document is acceptable. Without it, a document is acceptable
	// when it is schema valid and no assertion failed.
	AcceptMatch string
}

// DescriptionBlock is a paragraph ("p", with Text) or a list ("ol" or "ul",
// with Items).
type DescriptionBlock struct {
	Kind  string
	Text  string
	Items []string
}

// Namespace binds a prefix.
type Namespace struct{ Prefix, URI string }

// Resource is a named file. Location is a URI relative to the repository.
type Resource struct{ Name, Location string }

// SchematronResource is the resource of a Schematron validation. PSVI is the
// optional attribute of the same name, which has no effect.
type SchematronResource struct {
	Resource
	PSVI string
}

// CustomLevel assigns an error level ("error", "warning" or "information") to
// the rules with the given IDs.
type CustomLevel struct {
	Level string
	IDs   []string
}

// ParseDefinition reads a scenarios.xml. The document must be valid against
// the scenarios schema of framework version 1.
func ParseDefinition(content []byte) (*Definition, error) {
	src, err := decodeXML(content)
	if err != nil {
		return nil, err
	}
	root, err := parseNode(src)
	if err != nil {
		return nil, err
	}
	if v, _ := root.attr("frameworkVersion"); !strings.HasPrefix(v, "1") || root.name.Space != nsScenarios {
		return nil, fmt.Errorf("scenario configuration is not supported, only definitions of %q are", nsScenarios)
	}
	res := engine.Validate(engine.ValidateRequest{Schemas: []string{xsd.Scenarios}, Instance: src})
	if !res.Valid {
		return nil, errors.New(joinDiagnostics(res.Diagnostics))
	}

	d := &Definition{
		Name:        token(root.elem(nsScenarios, "name").stringValue()),
		Author:      token(root.elem(nsScenarios, "author").stringValue()),
		Date:        trimXML(root.elem(nsScenarios, "date").stringValue()),
		Description: parseDescription(root.elem(nsScenarios, "description")),
	}
	d.NoScenarioReport = parseResource(root.elem(nsScenarios, "noScenarioReport"))
	for _, s := range root.elems(nsScenarios, "scenario") {
		d.Scenarios = append(d.Scenarios, parseScenario(s))
	}
	return d, nil
}

func parseScenario(n *node) ScenarioDefinition {
	s := ScenarioDefinition{
		Name:        token(n.elem(nsScenarios, "name").stringValue()),
		Description: parseDescription(n.elem(nsScenarios, "description")),
		Match:       n.elem(nsScenarios, "match").stringValue(),
		AcceptMatch: n.elem(nsScenarios, "acceptMatch").stringValue(),
	}
	for _, ns := range n.elems(nsScenarios, "namespace") {
		s.Namespaces = append(s.Namespaces, Namespace{ns.attrValue("prefix"), trimXML(ns.stringValue())})
	}
	for _, r := range n.elem(nsScenarios, "validateWithXmlSchema").elems(nsScenarios, "resource") {
		s.Schemas = append(s.Schemas, resourceOf(r))
	}
	for _, v := range n.elems(nsScenarios, "validateWithSchematron") {
		s.Schematrons = append(s.Schematrons, SchematronResource{parseResource(v), trimXML(v.attrValue("psvi"))})
	}
	if cr := n.elem(nsScenarios, "createReport"); cr != nil {
		r := parseResource(cr)
		s.Report = &r
		for _, l := range cr.elems(nsScenarios, "customLevel") {
			s.CustomLevels = append(s.CustomLevels, CustomLevel{
				Level: token(l.attrValue("level")), IDs: strings.FieldsFunc(l.stringValue(), isXMLSpace)})
		}
	}
	return s
}

func parseResource(parent *node) Resource { return resourceOf(parent.elem(nsScenarios, "resource")) }

func resourceOf(n *node) Resource {
	return Resource{
		Name:     token(n.elem(nsScenarios, "name").stringValue()),
		Location: trimXML(n.elem(nsScenarios, "location").stringValue()),
	}
}

func parseDescription(n *node) []DescriptionBlock {
	if n == nil {
		return nil
	}
	var r []DescriptionBlock
	for _, c := range n.children {
		switch c.name.Local {
		case "":
		case "p":
			r = append(r, DescriptionBlock{Kind: "p", Text: normalized(c.stringValue())})
		default:
			b := DescriptionBlock{Kind: c.name.Local}
			for _, li := range c.elems(nsScenarios, "li") {
				b.Items = append(b.Items, normalized(li.stringValue()))
			}
			r = append(r, b)
		}
	}
	return r
}

// XML returns the definition as a scenarios.xml.
func (d *Definition) XML() string {
	w := &xmlWriter{}
	w.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	w.start("s:scenarios", "xmlns:s", nsScenarios, "frameworkVersion", FrameworkVersion)
	w.elem("s:name", d.Name)
	if d.Author != "" {
		w.elem("s:author", d.Author)
	}
	w.elem("s:date", d.Date)
	desc := d.Description
	if len(desc) == 0 {
		desc = []DescriptionBlock{{Kind: "p"}}
	}
	w.description(desc)
	for i := range d.Scenarios {
		w.scenario(&d.Scenarios[i])
	}
	w.start("s:noScenarioReport")
	w.resource(d.NoScenarioReport)
	w.end("s:noScenarioReport")
	w.end("s:scenarios")
	return w.String()
}

func (w *xmlWriter) scenario(s *ScenarioDefinition) {
	w.start("s:scenario")
	w.elem("s:name", s.Name)
	if len(s.Description) > 0 {
		w.description(s.Description)
	}
	for _, ns := range s.Namespaces {
		w.elem("s:namespace", ns.URI, "prefix", ns.Prefix)
	}
	w.elem("s:match", s.Match)
	w.start("s:validateWithXmlSchema")
	for _, r := range s.Schemas {
		w.resource(r)
	}
	w.end("s:validateWithXmlSchema")
	for _, r := range s.Schematrons {
		if r.PSVI != "" {
			w.start("s:validateWithSchematron", "psvi", r.PSVI)
		} else {
			w.start("s:validateWithSchematron")
		}
		w.resource(r.Resource)
		w.end("s:validateWithSchematron")
	}
	if s.Report != nil {
		w.start("s:createReport")
		w.resource(*s.Report)
		for _, l := range s.CustomLevels {
			w.elem("s:customLevel", strings.Join(l.IDs, " "), "level", l.Level)
		}
		w.end("s:createReport")
	}
	if s.AcceptMatch != "" {
		w.elem("s:acceptMatch", s.AcceptMatch)
	}
	w.end("s:scenario")
}

func (w *xmlWriter) description(d []DescriptionBlock) {
	w.start("s:description")
	for _, b := range d {
		if b.Kind == "p" {
			w.elem("s:p", b.Text)
			continue
		}
		w.start("s:" + b.Kind)
		for _, li := range b.Items {
			w.elem("s:li", li)
		}
		w.end("s:" + b.Kind)
	}
	w.end("s:description")
}

func (w *xmlWriter) resource(r Resource) {
	w.start("s:resource")
	w.elem("s:name", r.Name)
	w.elem("s:location", r.Location)
	w.end("s:resource")
}
