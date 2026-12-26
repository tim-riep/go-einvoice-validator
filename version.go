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

import "runtime/debug"

const (
	// Name is the engine name written into reports.
	Name = "go-einvoice-validator"
	// FrameworkVersion is the version of the KoSIT validator framework
	// formats (scenarios, createReportInput) this package implements.
	FrameworkVersion = "1.0.2"

	modulePath = "github.com/tim-riep/go-einvoice-validator"
)

// version can be set at link time: -ldflags "-X <module>.version=v1.2.3".
var version string

// Version returns the version of this module, or "dev" when unknown.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	v := ""
	if info.Main.Path == modulePath {
		v = info.Main.Version
	}
	for _, d := range info.Deps {
		if d.Path == modulePath {
			v = d.Version
		}
	}
	if v == "" || v == "(devel)" {
		return "dev"
	}
	return v
}
