// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

package daemon

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	validator "github.com/tim-riep/go-einvoice-validator"
)

func newTestCheck(t *testing.T) *validator.Check {
	t.Helper()
	cfg, err := validator.Load("../testdata/simple/scenarios.xml", validator.WithRepository("../testdata/simple/repository"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := validator.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHandler(t *testing.T) {
	check := newTestCheck(t)
	file := func(name string) string {
		b, err := os.ReadFile("../testdata/simple/input/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const xml = "application/xml"
	for name, tt := range map[string]struct {
		daemon                          Daemon
		method, path, contentType, body string
		status                          int
		contains                        string
	}{
		"acceptable":        {Daemon{}, "POST", "/", xml, file("simple.xml"), 200, "supplied_instance_1"},
		"name":              {Daemon{}, "POST", "/path/my.xml?a=b", xml, file("simple.xml"), 200, ">my.xml<"},
		"no content type":   {Daemon{}, "POST", "/", "", file("simple.xml"), 200, "<report"},
		"rejected":          {Daemon{}, "POST", "/", xml, file("foo-schematron-invalid.xml"), 406, "<report"},
		"unknown":           {Daemon{}, "POST", "/", xml, file("unknown.xml"), 406, "<report"},
		"not well-formed":   {Daemon{}, "POST", "/", xml, "no xml", 422, "<report"},
		"empty":             {Daemon{}, "POST", "/", xml, "", 400, "No content"},
		"multipart":         {Daemon{}, "POST", "/", "multipart/form-data; boundary=x", "x", 400, "No content"},
		"method":            {Daemon{}, "PUT", "/", xml, "x", 405, "not supported"},
		"gui":               {Daemon{}, "GET", "/", "", "", 200, "KoSIT"},
		"gui, unknown page": {Daemon{}, "GET", "/missing", "", "", 404, ""},
		"gui disabled":      {Daemon{DisableGUI: true}, "GET", "/", "", "", 405, ""},
		"health":            {Daemon{}, "GET", "/server/health", "", "", 200, "<status>UP</status>"},
		"config":            {Daemon{}, "GET", "/server/config", "", "", 200, "HTML-TestSuite"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(tt.daemon.Handler(check))
			defer srv.Close()
			req, err := http.NewRequestWithContext(t.Context(), tt.method, srv.URL+tt.path, strings.NewReader(tt.body))
			if err != nil {
				t.Fatal(err)
			}
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tt.status || !strings.Contains(string(b), tt.contains) {
				t.Errorf("status %d, want %d: %s", res.StatusCode, tt.status, b)
			}
		})
	}
}

func TestRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	// Another process may own the port: what counts is that Run returns.
	d := &Daemon{Port: 18099, Started: func(string) { cancel() }}
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, newTestCheck(t)) }()
	select {
	case err := <-done:
		if err != nil {
			t.Skip(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("daemon does not stop")
	}
	cancel()
}
