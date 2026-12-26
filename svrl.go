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
	"encoding/xml"
	"errors"
	"slices"
	"strings"

	"github.com/tim-riep/go-xslt/engine"
)

// SVRLKind is the kind of an SVRLEntry.
type SVRLKind string

// Kinds of SVRL entries.
const (
	ActivePattern    SVRLKind = "active-pattern"
	FiredRule        SVRLKind = "fired-rule"
	FailedAssert     SVRLKind = "failed-assert"
	SuccessfulReport SVRLKind = "successful-report"
)

// SVRLEntry is one entry of a Schematron result. Which fields are set depends
// on its Kind.
type SVRLEntry struct {
	Kind     SVRLKind
	ID       string
	Name     string // active-pattern, fired-rule
	Context  string // fired-rule
	Flag     string
	Role     string
	Location string // failed-assert, successful-report
	Test     string // failed-assert, successful-report
	Text     string // failed-assert, successful-report
}

// SchematronOutput is the result of one Schematron validation (SVRL).
type SchematronOutput struct {
	Title   string
	Entries []SVRLEntry

	root *node
	size int // approximate length of the SVRL document
}

// FailedAsserts returns the entries of kind FailedAssert.
func (o *SchematronOutput) FailedAsserts() []SVRLEntry { return o.filter(FailedAssert) }

// FiredRules returns the entries of kind FiredRule.
func (o *SchematronOutput) FiredRules() []SVRLEntry { return o.filter(FiredRule) }

// ActivePatterns returns the entries of kind ActivePattern.
func (o *SchematronOutput) ActivePatterns() []SVRLEntry { return o.filter(ActivePattern) }

func (o *SchematronOutput) filter(k SVRLKind) []SVRLEntry {
	var r []SVRLEntry
	for _, e := range o.Entries {
		if e.Kind == k {
			r = append(r, e)
		}
	}
	return r
}

func emptySchematronOutput() *SchematronOutput {
	return &SchematronOutput{root: &node{name: xml.Name{Space: nsSVRL, Local: "schematron-output"}}}
}

// svrlAttrs lists the attributes the report input schema knows per element.
var svrlAttrs = map[string][]string{
	"schematron-output":             {"phase", "schemaVersion", "title"},
	"ns-prefix-in-attribute-values": {"prefix", "uri"},
	"active-pattern":                {"documents", "id", "name", "role"},
	"fired-rule":                    {"context", "flag", "id", "name", "role"},
	"failed-assert":                 {"flag", "id", "location", "role", "test"},
	"successful-report":             {"flag", "id", "location", "role", "test"},
	"diagnostic-reference":          {"diagnostic"},
	"property-reference":            {"property", "role", "scheme"},
	"dir":                           {"class", "dir"},
	"emph":                          {"class"},
	"span":                          {"class"},
}

var svrlTokenAttrs = []string{"id", "flag", "phase", "diagnostic", "property", "prefix"}

// readSVRL reads the output of a Schematron stylesheet. What the SVRL schema
// of the framework does not define is dropped, so that report stylesheets see
// the same structure as with the original validator.
func readSVRL(d *engine.Document) (*SchematronOutput, error) {
	out := emptySchematronOutput()
	var n *node
	for e := range d.Root().Elements() {
		n = treeOf(e, &out.size)
		break
	}
	if n == nil {
		return nil, errors.New("no root element found")
	}
	out.root.attrs = svrlKnownAttrs("schematron-output", n)
	out.Title = n.attrValue("title")
	for _, c := range n.elems(nsSVRL, "text") {
		out.root.children = append(out.root.children, svrlText(c))
	}
	for _, c := range n.elems(nsSVRL, "ns-prefix-in-attribute-values") {
		out.root.children = append(out.root.children, &node{name: c.name, attrs: svrlKnownAttrs(c.name.Local, c)})
	}
	for _, c := range n.children {
		if c.name.Space != nsSVRL {
			continue
		}
		kind := SVRLKind(c.name.Local)
		var p *node
		switch kind {
		case ActivePattern, FiredRule, FailedAssert, SuccessfulReport:
			p = &node{name: c.name, attrs: svrlKnownAttrs(c.name.Local, c)}
		default:
			continue
		}
		switch kind {
		case FailedAssert, SuccessfulReport:
			for _, ref := range []string{"diagnostic-reference", "property-reference"} {
				for _, r := range c.elems(nsSVRL, ref) {
					rn := &node{name: r.name, attrs: svrlKnownAttrs(ref, r)}
					if t := r.elem(nsSVRL, "text"); t != nil {
						rn.children = append(rn.children, svrlText(t))
					}
					p.children = append(p.children, rn)
				}
			}
			if t := c.elem(nsSVRL, "text"); t != nil {
				p.children = append(p.children, svrlText(t))
			}
		}
		out.root.children = append(out.root.children, p)
		out.Entries = append(out.Entries, SVRLEntry{
			Kind: kind, ID: p.attrValue("id"), Name: p.attrValue("name"), Context: p.attrValue("context"),
			Flag: p.attrValue("flag"), Role: p.attrValue("role"), Location: p.attrValue("location"),
			Test: p.attrValue("test"), Text: strings.TrimSpace(p.elem(nsSVRL, "text").stringValue()),
		})
	}
	return out, nil
}

// svrlKnownAttrs removes the attributes of n that are not in svrlAttrs and
// returns the others.
func svrlKnownAttrs(elem string, n *node) []xml.Attr {
	known := svrlAttrs[elem]
	n.attrs = slices.DeleteFunc(n.attrs, func(a xml.Attr) bool {
		return a.Name.Space != "" || !slices.Contains(known, a.Name.Local)
	})
	for i, a := range n.attrs {
		if slices.Contains(svrlTokenAttrs, a.Name.Local) {
			n.attrs[i].Value = token(a.Value)
		}
	}
	return n.attrs
}

// svrlText copies rich text: text, dir, span, emph and foreign elements.
func svrlText(n *node) *node {
	r := &node{name: n.name, attrs: n.attrs}
	for _, c := range n.children {
		if c.name.Space != nsSVRL {
			r.children = append(r.children, c)
			continue
		}
		switch c.name.Local {
		case "dir", "span", "emph":
			r.children = append(r.children, &node{name: c.name, attrs: svrlKnownAttrs(c.name.Local, c),
				children: []*node{{text: c.stringValue()}}})
		}
	}
	return r
}
