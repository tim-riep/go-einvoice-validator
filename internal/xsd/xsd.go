// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

// Package xsd embeds the schemas and the identity stylesheet of the KoSIT
// validator framework. The embedded files are unmodified copies.
package xsd

import _ "embed"

// The schema documents and the stylesheet.
var (
	//go:embed scenarios.xsd
	Scenarios string
	//go:embed createReportInput.xsd
	CreateReportInput string
	//go:embed svrl-kosit.xsd
	SVRL string
	//go:embed xml.xsd
	XML string
	//go:embed identity.xsl
	Identity string
)
