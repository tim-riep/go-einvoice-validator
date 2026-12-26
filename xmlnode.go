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
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tim-riep/go-xslt/engine"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/unicode"
)

const (
	nsScenarios   = "http://www.xoev.de/de/validator/framework/1/scenarios"
	nsReportInput = "http://www.xoev.de/de/validator/framework/1/createreportinput"
	nsSVRL        = "http://purl.oclc.org/dsdl/svrl"
	nsXML         = "http://www.w3.org/XML/1998/namespace"
)

var errDoctype = errors.New("DOCTYPE is disallowed")

var xmlDecl = regexp.MustCompile(`^<\?xml\s[^>]*?encoding\s*=\s*["']([A-Za-z0-9._:-]+)["']`)

// decodeXML converts a document to UTF-8, according to its byte order mark or
// encoding declaration, and refuses document type declarations: they are what
// external entities and entity expansion attacks need.
func decodeXML(b []byte) (string, error) {
	var enc encoding.Encoding
	switch {
	case hasPrefix(b, 0xEF, 0xBB, 0xBF):
		b = b[3:]
	case hasPrefix(b, 0xFE, 0xFF), hasPrefix(b, 0xFF, 0xFE):
		enc = unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	case hasPrefix(b, 0, '<', 0, '?'):
		enc = unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)
	case hasPrefix(b, '<', 0, '?', 0):
		enc = unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)
	default:
		if m := xmlDecl.FindSubmatch(b); m != nil && !strings.EqualFold(string(m[1]), "UTF-8") {
			e, err := ianaindex.IANA.Encoding(string(m[1]))
			if err != nil || e == nil {
				return "", fmt.Errorf("unsupported encoding %q", m[1])
			}
			enc = e
		}
	}
	if enc != nil {
		d, err := enc.NewDecoder().Bytes(b)
		if err != nil {
			return "", fmt.Errorf("invalid byte sequence: %w", err)
		}
		b = d
	}
	s := string(b)
	if !utf8.ValidString(s) {
		return "", errors.New("invalid UTF-8 byte sequence")
	}
	// The text is UTF-8 from here on, so the declaration has to say so.
	if m := xmlDecl.FindStringSubmatchIndex(s); m != nil {
		s = s[:m[2]] + "UTF-8" + s[m[3]:]
	}
	if hasDoctype(s) {
		return "", errDoctype
	}
	return s, nil
}

func hasPrefix(b []byte, p ...byte) bool {
	return len(b) >= len(p) && string(b[:len(p)]) == string(p)
}

// hasDoctype reports whether the prolog holds a document type declaration.
func hasDoctype(s string) bool {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		var end string
		switch {
		case strings.HasPrefix(s, "<!--"):
			s, end = s[4:], "-->"
		case strings.HasPrefix(s, "<?"):
			s, end = s[2:], "?>"
		default:
			return strings.HasPrefix(s, "<!DOCTYPE")
		}
		i := strings.Index(s, end)
		if i < 0 {
			return false
		}
		s = s[i+len(end):]
	}
}

// node is an element or, with an empty name, text. Comments and processing
// instructions are dropped.
type node struct {
	name     xml.Name
	attrs    []xml.Attr
	children []*node
	text     string
}

func (n *node) isElem(space, local string) bool {
	return n.name.Space == space && n.name.Local == local
}

func (n *node) attr(local string) (string, bool) {
	for _, a := range n.attrs {
		if a.Name.Space == "" && a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

func (n *node) attrValue(local string) string {
	v, _ := n.attr(local)
	return v
}

func (n *node) elems(space, local string) []*node {
	var r []*node
	for _, c := range n.children {
		if c.isElem(space, local) {
			r = append(r, c)
		}
	}
	return r
}

func (n *node) elem(space, local string) *node {
	if e := n.elems(space, local); len(e) > 0 {
		return e[0]
	}
	return nil
}

func (n *node) stringValue() string {
	if n == nil {
		return ""
	}
	if n.name.Local == "" {
		return n.text
	}
	var b strings.Builder
	for _, c := range n.children {
		b.WriteString(c.stringValue())
	}
	return b.String()
}

// parseNode parses decoded XML and returns the document element.
func parseNode(s string) (*node, error) {
	d := xml.NewDecoder(strings.NewReader(s))
	var root *node
	var stack []*node
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := t.(type) {
		case xml.StartElement:
			// The decoder makes a new slice for each element.
			n := &node{name: t.Name, attrs: slices.DeleteFunc(t.Attr, func(a xml.Attr) bool {
				return a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns"
			})}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.children = append(p.children, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.children = append(p.children, &node{text: string(t)})
			}
		case xml.Directive:
			return nil, errDoctype
		}
	}
	if root == nil {
		return nil, errors.New("no root element found")
	}
	return root, nil
}

// treeOf copies an element of a document. It adds the approximate length of the
// element as text to size.
func treeOf(e engine.Node, size *int) *node {
	name := e.Name()
	n := &node{name: xml.Name{Space: name.Space, Local: name.Local}}
	*size += 2*len(name.Local) + 16
	for a := range e.Attrs() {
		an, v := a.Name(), a.Value()
		n.attrs = append(n.attrs, xml.Attr{Name: xml.Name{Space: an.Space, Local: an.Local}, Value: v})
		*size += len(an.Local) + len(v) + 4
	}
	for c := range e.Children() {
		switch c.Kind() {
		case engine.NodeElement:
			n.children = append(n.children, treeOf(c, size))
		case engine.NodeText:
			t := c.Value()
			n.children = append(n.children, &node{text: t})
			*size += len(t)
		}
	}
	return n
}

// xmlWriter writes the elements of the framework namespaces with fixed
// prefixes that the root element declares.
type xmlWriter struct{ strings.Builder }

var fixedPrefixes = map[string]string{nsReportInput: "in", nsScenarios: "s", nsSVRL: "svrl"}

// start opens an element; attrs are name/value pairs.
func (w *xmlWriter) start(name string, attrs ...string) {
	w.WriteByte('<')
	w.WriteString(name)
	for i := 0; i < len(attrs); i += 2 {
		w.attr(attrs[i], attrs[i+1])
	}
	w.WriteByte('>')
}

func (w *xmlWriter) attr(name, value string) {
	w.WriteByte(' ')
	w.WriteString(name)
	w.WriteString(`="`)
	w.escape(value)
	w.WriteByte('"')
}

func (w *xmlWriter) end(name string) {
	w.WriteString("</")
	w.WriteString(name)
	w.WriteByte('>')
}

func (w *xmlWriter) elem(name, text string, attrs ...string) {
	w.start(name, attrs...)
	w.escape(text)
	w.end(name)
}

// node writes a tree. Elements of other namespaces declare them locally.
func (w *xmlWriter) node(n *node) {
	if n.name.Local == "" {
		w.escape(n.text)
		return
	}
	name := n.name.Local
	p, fixed := fixedPrefixes[n.name.Space]
	if fixed {
		name = p + ":" + name
	}
	w.WriteByte('<')
	w.WriteString(name)
	if !fixed {
		w.attr("xmlns", n.name.Space)
	}
	for i, a := range n.attrs {
		switch a.Name.Space {
		case "":
			w.attr(a.Name.Local, a.Value)
		case nsXML:
			w.attr("xml:"+a.Name.Local, a.Value)
		default:
			ap := fmt.Sprintf("a%d", i)
			w.attr("xmlns:"+ap, a.Name.Space)
			w.attr(ap+":"+a.Name.Local, a.Value)
		}
	}
	w.WriteByte('>')
	for _, c := range n.children {
		w.node(c)
	}
	w.end(name)
}

// escapeXML escapes text for element content and attribute values.
func escapeXML(s string) string {
	w := &xmlWriter{}
	w.escape(s)
	return w.String()
}

// escape writes text for element content and attribute values. Characters XML
// does not allow and invalid UTF-8 become U+FFFD.
func (w *xmlWriter) escape(s string) {
	done := 0
	for i, r := range s {
		var esc string
		switch {
		case r == '&':
			esc = "&amp;"
		case r == '<':
			esc = "&lt;"
		case r == '>':
			esc = "&gt;"
		case r == '"':
			esc = "&quot;"
		case r == '\t':
			esc = "&#9;"
		case r == '\n':
			esc = "&#10;"
		case r == '\r':
			esc = "&#13;"
		case r < 0x20 || r == 0xFFFE || r == 0xFFFF:
			esc = "\uFFFD"
		case r == utf8.RuneError:
			// Either U+FFFD itself or one invalid byte.
			if _, n := utf8.DecodeRuneInString(s[i:]); n > 1 {
				continue
			}
			esc = "\uFFFD"
		default:
			continue
		}
		w.WriteString(s[done:i])
		w.WriteString(esc)
		_, n := utf8.DecodeRuneInString(s[i:])
		done = i + n
	}
	w.WriteString(s[done:])
}

// normalized applies the white space rule of xs:normalizedString.
func normalized(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return ' '
		}
		return r
	}, s)
}

// token applies the white space rule of xs:token.
func token(s string) string {
	return strings.Join(strings.FieldsFunc(s, isXMLSpace), " ")
}

func trimXML(s string) string { return strings.TrimFunc(s, isXMLSpace) }

func isXMLSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }
