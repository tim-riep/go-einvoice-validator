// Copyright 2017-2026 Koordinierungsstelle für IT-Standards (KoSIT)
// Copyright 2026 Tim Riep
//
// Licensed under the Apache License, Version 2.0; see the LICENSE file.
// SPDX-License-Identifier: Apache-2.0
//
// This file is derived from the KoSIT XML Validator
// (https://github.com/itplr-kosit/validator). It has been modified: ported
// from Java to Go and adapted to the go-xslt engine. See NOTICE.

// Package cli implements the command line interface of the validator.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	validator "github.com/tim-riep/go-einvoice-validator"
	"github.com/tim-riep/go-einvoice-validator/daemon"
)

// Exit codes. Between them is the number of rejected documents.
const (
	exitOK          = 0
	exitMaxRejected = 253
	exitConfig      = 254 // -2 in the original
	exitUsage       = 255 // -1 in the original
)

const defaultName = "default_"

type app struct {
	*options
	stdin          io.Reader
	stdout, stderr io.Writer
	color          bool
	log            *slog.Logger
}

// Main runs the program and returns its exit code.
func Main(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o, err := parseOptions(append([]string(nil), args...))
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n\n%s", err, usage)
		return exitUsage
	}
	if o.help {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	fmt.Fprintf(stdout, "%s version %s\n", validator.Name, validator.Version())
	if o.version {
		return exitOK
	}
	o.tuneGC()
	a := &app{options: o, stdin: stdin, stdout: stdout, stderr: stderr, color: isTerminal(stdout) && os.Getenv("NO_COLOR") == "",
		log: slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: o.logLevel}))}

	var code int
	if o.daemon {
		err = a.runDaemon(ctx)
	} else {
		code, err = a.runCLI(ctx)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return exitConfig
	}
	return code
}

func isTerminal(w any) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func (a *app) printf(format string, args ...any) { fmt.Fprintf(a.stdout, format, args...) }

func (a *app) loadCheck() (*validator.Check, error) {
	repos := map[string]string{}
	for _, r := range a.repositories {
		repos[r.name] = r.path
		used := r.name == defaultName+"1"
		for _, s := range a.scenarios {
			used = used || s.name == r.name
		}
		if !used {
			fmt.Fprintf(a.stderr, "Warning: repository definition %q is not used\n", r.name)
		}
	}
	var configs []*validator.Configuration
	for _, s := range a.scenarios {
		repo, ok := repos[s.name]
		if !ok {
			repo, ok = repos[defaultName+"1"]
		}
		if !ok {
			if !strings.HasPrefix(s.name, defaultName) {
				return nil, fmt.Errorf("no repository location for scenario definition %q specified", s.name)
			}
			repo = filepath.Dir(s.path)
		}
		a.printf("Loading scenarios from  %s\nUsing repository  %s\n\n", s.path, repo)
		c, err := validator.Load(s.path, validator.WithRepository(repo))
		if err != nil {
			return nil, err
		}
		d := c.Definition()
		a.printf("Loaded %q by %s from %s\nThe following scenarios are available:\n", d.Name, d.Author, d.Date)
		for _, sc := range d.Scenarios {
			a.printf("%s\n", colored("  * "+sc.Name, green, a.color))
		}
		a.printf("\n")
		configs = append(configs, c)
	}
	check, err := validator.New(configs...)
	if err != nil {
		return nil, err
	}
	check.SetLogger(a.log)
	return check, nil
}

func (a *app) runDaemon(ctx context.Context) error {
	if a.cli {
		fmt.Fprintln(a.stderr, "Mixed mode configuration detected. CLI options are ignored in daemon mode.")
	}
	check, err := a.loadCheck()
	if err != nil {
		return err
	}
	a.printf("Starting daemon mode ...\n")
	d := &daemon.Daemon{Host: a.host, Port: a.port, Threads: a.threads, DisableGUI: a.disableGUI, Logger: a.log,
		Started: func(addr string) { a.printf("Daemon started. Visit http://%s\n", addr) }}
	err = d.Run(ctx, check)
	if err == nil {
		a.printf("Shutting down daemon ...\n")
	}
	return err
}

// target is a document to check; it is read when its turn comes.
type target struct {
	name string
	open func() (*validator.Input, error)
}

func (a *app) targets() ([]target, error) {
	var ts []target
	add := func(f string) {
		ts = append(ts, target{f, func() (*validator.Input, error) { return validator.FileInput(f) }})
	}
	for _, f := range a.files {
		fi, err := os.Stat(f)
		if err != nil {
			fmt.Fprintf(a.stderr, "Warning: test target %s does not exist and is ignored\n", f)
			continue
		}
		if !fi.IsDir() {
			add(f)
			continue
		}
		entries, err := os.ReadDir(f)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".xml") {
				add(filepath.Join(f, e.Name()))
			}
		}
	}
	// Like the original, documents can be piped in. With files given stdin is
	// left alone: it may be a pipe nobody writes to.
	if len(a.files) == 0 && !isTerminal(a.stdin) {
		b, err := io.ReadAll(a.stdin)
		if err != nil {
			return nil, err
		}
		if len(b) > 0 {
			ts = append(ts, target{"stdin", func() (*validator.Input, error) { return validator.NewInput(b, "stdin") }})
		}
	}
	if len(ts) == 0 {
		return nil, errors.New("no test targets found, nothing to check")
	}
	return ts, nil
}

// outcome is what remains of a checked document.
type outcome struct {
	row              []cell
	report           string
	acceptable       bool
	successful       bool
	assertions       int
	failedAssertions []string
	err              error // the results could not be written
}

func (a *app) runCLI(ctx context.Context) (int, error) {
	var as *assertions
	if a.options.assertions != "" {
		var err error
		if as, err = loadAssertions(a.options.assertions); err != nil {
			return 0, err
		}
	}
	targets, err := a.targets()
	if err != nil {
		return 0, err
	}
	check, err := a.loadCheck()
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(a.outputDir, 0o777); err != nil {
		return 0, fmt.Errorf("invalid target directory: %w", err)
	}

	a.printf("Processing of %d objects started\n", len(targets))
	start := time.Now()
	// The documents are checked in parallel and collected in order. The
	// buffer of the queue bounds how far the workers run ahead.
	queue := make(chan chan outcome, runtime.GOMAXPROCS(0))
	go func() {
		defer close(queue)
		for _, t := range targets {
			res := make(chan outcome, 1)
			queue <- res
			go func() { res <- a.process(ctx, check, as, t) }()
		}
	}()
	var rows [][]cell
	var done, accepted, failures, asserted, failedAssertions int
	tick := time.Now()
	for res := range queue {
		o := <-res
		if o.err != nil {
			err = errors.Join(err, o.err)
		}
		if a.print && o.report != "" {
			a.printf("%s\n", o.report)
		}
		for _, f := range o.failedAssertions {
			fmt.Fprintf(a.stderr, "Assertion mismatch in %s: %s\n", o.row[0].text, f)
		}
		done++
		if o.acceptable {
			accepted++
		}
		if !o.successful {
			failures++
		}
		asserted += o.assertions
		failedAssertions += len(o.failedAssertions)
		rows = append(rows, o.row)
		if time.Since(tick) > 5*time.Second {
			tick = time.Now()
			a.printf("%d/%d objects processed\n", done, len(targets))
		}
	}
	rejected := done - accepted
	a.printf("Processing of %d objects completed in %dms\n", done, time.Since(start).Milliseconds())
	a.printf("Results:\n%s", renderGrid([]column{{"File", 60, 3, false}, {"Schema", 7, 1, true}, {"Schematron", 10, 1, true},
		{"Acceptance", 10, 1, true}, {"Error/Description", 60, 3, false}}, rows, a.color))
	a.printf("Acceptable: %s  Rejected: %s", colored(strconv.Itoa(accepted), green, a.color), colored(strconv.Itoa(rejected), red, a.color))
	if failures > 0 {
		a.printf("  Processing errors: %s", colored(strconv.Itoa(failures), red, a.color))
	}
	a.printf("\n")
	if asserted > 0 {
		a.printf("Assertions run: %d, Assertions failed: %d\n", asserted, failedAssertions)
	}
	if a.memoryStats {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		a.printf("Memory: %d MB heap in use, %d MB obtained from the system\n", m.HeapInuse>>20, m.Sys>>20)
	}
	if err != nil {
		return 0, err
	}

	// With assertions, they decide: the documents of such a test are often
	// meant to be rejected.
	code := exitOK
	if asserted > 0 {
		code = failedAssertions
	} else {
		code = rejected
	}
	msg, col := "  Validation successful!  ", green
	if code != exitOK {
		msg, col = "    Validation failed!    ", red
	}
	line := strings.Repeat("#", 30)
	a.printf("\n%s\n# %s #\n%s\n", line, colored(msg, col, a.color), line)
	return min(code, exitMaxRejected), nil
}

// process checks one document and writes its result files.
func (a *app) process(ctx context.Context, check *validator.Check, as *assertions, t target) outcome {
	in, err := t.open()
	if err != nil {
		return outcome{err: err, row: []cell{{t.name, red}, {"N", red}, {"N", red}, {string(validator.Undefined), red}, {err.Error(), ""}}}
	}
	res := check.Check(ctx, in)
	name := in.BaseName()
	o := outcome{acceptable: res.Acceptable(), successful: res.ProcessingSuccessful()}
	if a.print {
		o.report = res.Report
	}

	write := func(file, content string) {
		o.err = errors.Join(o.err, os.WriteFile(filepath.Join(a.outputDir, file), []byte(content), 0o666))
	}
	if res.Report != "" {
		write(a.reportName(name), res.Report)
	}
	if a.extractHTML {
		html, err := res.ExtractHTML(ctx)
		o.err = errors.Join(o.err, err)
		for _, h := range html {
			f := name
			if h.Type != "" {
				f += "-" + strings.NewReplacer("/", "_", `\`, "_").Replace(h.Type)
			}
			write(f+".html", h.Content)
		}
	}
	if a.serializeInput {
		write(name+"-reportInput.xml", res.Input.XML())
	}
	if as != nil {
		o.assertions, o.failedAssertions = as.check(ctx, name, res.Report)
		if o.assertions == 0 {
			a.log.Warn("can not find assertions", "input", in.Name())
		}
	}

	color, yes := red, func(b bool) string {
		if b {
			return "Y"
		}
		return "N"
	}
	if o.acceptable {
		color = green
	}
	msgs := append([]string(nil), res.ProcessingErrors()...)
	for _, v := range res.SchemaViolations() {
		msgs = append(msgs, v.Message)
	}
	for _, f := range res.FailedAsserts() {
		msgs = append(msgs, f.Text)
	}
	o.row = []cell{{t.name, color}, {yes(res.SchemaValid()), color}, {yes(res.SchematronValid()), color},
		{string(res.Recommendation), color}, {strings.Join(msgs, ";"), ""}}
	return o
}

func (a *app) reportName(base string) string {
	n := base
	if a.prefix != "" {
		n = a.prefix + "-" + n
	}
	if a.postfix != "" {
		n += "-" + a.postfix
	} else if a.prefix == "" {
		n += "-report"
	}
	return n + ".xml"
}
