// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

// Package daemon offers the validator as an HTTP service.
//
// A POST request to any path checks its body and answers with the report. The
// last path segment is the name of the document. The status is 200 for
// acceptable documents, 406 for rejected ones and 422 for processing errors
// and documents that are not well-formed. There is no authentication.
package daemon

import (
	"context"
	_ "embed"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	validator "github.com/tim-riep/go-einvoice-validator"
)

//go:embed index.html
var indexHTML []byte

// Daemon is the configuration of the service. The zero value listens on
// localhost:8080.
type Daemon struct {
	Host string
	Port int // 0: 8080
	// Threads is the number of validations that run in parallel; default is
	// the number of CPUs.
	Threads    int
	DisableGUI bool
	Logger     *slog.Logger
	// Started is called with the address once the service is listening.
	Started func(addr string)
}

// Run serves until ctx is done, then waits for running requests.
func (d *Daemon) Run(ctx context.Context, check *validator.Check) error {
	host, port := d.Host, d.Port
	if host == "" {
		host = "localhost"
	}
	if port == 0 {
		port = 8080
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("can not start HTTP server: %w", err)
	}
	if d.Started != nil {
		d.Started(l.Addr().String())
	}
	srv := &http.Server{Handler: d.Handler(check), ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return srv.Shutdown(stop)
	}
}

// Handler returns the service as an http.Handler for use in another server.
func (d *Daemon) Handler(check *validator.Check) http.Handler {
	threads := d.Threads
	if threads <= 0 {
		threads = runtime.GOMAXPROCS(0)
	}
	s := &server{check: check, log: d.Logger, gui: !d.DisableGUI, slots: make(chan struct{}, threads)}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/server/health", s.health)
	mux.HandleFunc("/server/config", s.config)
	// No pattern of the mux: it would redirect paths such as //a.xml.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/server/") {
			mux.ServeHTTP(w, r)
			return
		}
		s.root(w, r)
	})
}

type server struct {
	check   *validator.Check
	log     *slog.Logger
	gui     bool
	slots   chan struct{}
	counter atomic.Int64
}

func (s *server) root(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost:
		s.validate(w, r)
	case r.Method == http.MethodGet && s.gui:
		if r.URL.Path != "/" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-src blob:; frame-ancestors 'none'")
		w.Write(indexHTML)
	default:
		http.Error(w, "Method "+r.Method+" not supported", http.StatusMethodNotAllowed)
	}
}

func (s *server) validate(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart") {
		http.Error(w, "No content supplied", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) == 0 {
		http.Error(w, "No content supplied", http.StatusBadRequest)
		return
	}
	name := path.Base(r.URL.Path)
	if name == "/" || name == "." {
		name = "supplied_instance_" + strconv.FormatInt(s.counter.Add(1), 10)
	}
	in, err := validator.NewInput(body, name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-r.Context().Done():
		return
	}
	res := s.check.Check(r.Context(), in)
	if res.Report == "" {
		msg := strings.Join(res.ProcessingErrors(), "; ")
		s.log.Error("no report created", "input", name, "error", msg)
		http.Error(w, "Internal error: "+msg, http.StatusInternalServerError)
		return
	}
	status := http.StatusUnprocessableEntity
	if res.ProcessingSuccessful() {
		status = http.StatusNotAcceptable
		if res.Acceptable() {
			status = http.StatusOK
		}
	}
	writeXML(w, status, []byte(res.Report))
}

func writeXML(w http.ResponseWriter, status int, b []byte) {
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	w.Write(b)
}

func (s *server) config(w http.ResponseWriter, _ *http.Request) {
	writeXML(w, http.StatusOK, s.check.Configurations()[0].Source())
}

func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	type application struct {
		Name    string `xml:"name"`
		Version string `xml:"version"`
		Build   string `xml:"build"`
	}
	type memory struct {
		Free  uint64 `xml:"freeMemory"`
		Max   uint64 `xml:"maxMemory"`
		Total uint64 `xml:"totalMemory"`
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	h := struct {
		XMLName     xml.Name    `xml:"http://www.xoev.de/de/validator/framework/1/daemon health"`
		Status      string      `xml:"status"`
		Application application `xml:"application"`
		Memory      memory      `xml:"memory"`
	}{
		Status:      "UP", // a Check always has scenarios
		Application: application{validator.Name, validator.Version(), buildRevision()},
		Memory:      memory{Free: m.Sys - m.HeapInuse, Max: uint64(debug.SetMemoryLimit(-1)), Total: m.Sys},
	}
	b, err := xml.Marshal(h)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeXML(w, http.StatusOK, b)
}

func buildRevision() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return "unknown"
}
