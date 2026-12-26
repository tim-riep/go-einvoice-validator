// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

// Package validator checks XML documents against XML Schema and Schematron
// rules that are grouped into scenarios, and creates a report with an accept
// or reject recommendation. It reads the scenario configurations of the KoSIT
// XML Validator, such as the one published for XRechnung.
//
// It is a Go port of the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator): concept, processing model,
// configuration format and report input format are KoSIT's work. XSLT, XPath
// and XML Schema are executed by go-xslt. This is not an official KoSIT
// product.
//
//	cfg, err := validator.Load("scenarios.xml")
//	check, err := validator.New(cfg)
//	in, err := validator.FileInput("invoice.xml")
//	res := check.Check(ctx, in)
//	fmt.Println(res.Acceptable(), res.Report)
package validator
