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
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// definition is a scenario or repository option: [name=]path.
type definition struct{ name, path string }

type options struct {
	scenarios    []definition
	repositories []definition
	debug        bool
	logLevel     slog.Level
	help         bool
	version      bool
	gcPercent    int   // 0: not given
	memoryLimit  int64 // bytes, 0: not given

	daemon     bool // any daemon option was given
	host       string
	port       int
	threads    int
	disableGUI bool

	cli            bool // any option or argument of the CLI mode was given
	outputDir      string
	extractHTML    bool
	serializeInput bool
	assertions     string
	postfix        string
	prefix         string
	memoryStats    bool
	print          bool
	files          []string
}

const levelOff = slog.Level(100)

const usage = `Usage: go-einvoice-validator -s [name=]scenarios.xml [-r [name=]repository]... [OPTIONS] [FILE]...

Structural and semantic validation of XML files. A FILE can be a directory,
whose *.xml files are checked; without FILE the document is read from stdin.

  -s, --scenarios [name=]file    Location of scenarios.xml (required, repeatable)
  -r, --repository [name=]dir    Directory containing scenario content (repeatable;
                                 default: the directory of the scenarios.xml)
  -d, --debug                    Print some more debug information
  -l, --log-level level          off, error, warn, info, debug or trace (default: off)
  -X, --debug-logging            Alias for -l debug
      --gc-percent n|off         Garbage collection: higher is faster and needs more
                                 memory (default: GOGC, else 400); off needs a limit
      --memory-limit size        Soft limit: collect garbage more often when memory use
                                 gets near it, e.g. 2GiB (default: GOMEMLIMIT, else none)
  -V, --version                  Print the version
  -?, --help                     Print this help message

CLI usage options
  -o, --output-directory dir     Directory for results (default: .)
  -h, --html, --extract-html     Save HTML content of the report as separate files
  -p, --print                    Print the report to stdout
  -c, --check-assertions file    Check the reports using defined assertions
  -m, --memory-stats             Print some memory stats
      --serialize-report-input   Save the report input
      --report-prefix text       Prefix of the report name
      --report-postfix text      Postfix of the report name

Daemon options
  -D, --daemon                   Start a daemon listening for validation requests
  -H, --host host                Hostname or IP address to bind (default: localhost)
  -P, --port port                Port to bind (default: 8080)
  -T, --threads n                Number of parallel validations (default: number of CPUs)
  -G, --disable-gui              Disable the GUI

Exit codes: 0 all documents are acceptable, 1-253 number of rejected documents
(253: or more), 254 configuration error, 255 wrong command line.
`

type option struct {
	group *bool
	flag  *bool              // option without value
	value func(string) error // option with value
}

func parseOptions(args []string) (*options, error) {
	o := &options{logLevel: levelOff, host: "localhost", port: 8080, outputDir: "."}
	str := func(p *string) func(string) error {
		return func(v string) error { *p = v; return nil }
	}
	num := func(p *int) func(string) error {
		return func(v string) (err error) {
			*p, err = strconv.Atoi(v)
			return err
		}
	}
	defs := func(p *[]definition) func(string) error {
		return func(v string) error {
			name, path, named := strings.Cut(v, "=")
			if !named {
				// Unnamed definitions belong together by position.
				n := 1
				for _, d := range *p {
					if strings.HasPrefix(d.name, defaultName) {
						n++
					}
				}
				name, path = defaultName+strconv.Itoa(n), v
			}
			d := definition{strings.TrimSpace(name), strings.TrimSpace(path)}
			if d.path == "" || strings.Contains(path, "=") {
				return errors.New("not a valid specification")
			}
			for _, x := range *p {
				if x.name == d.name {
					return fmt.Errorf("name %q is used twice", d.name)
				}
			}
			*p = append(*p, d)
			return nil
		}
	}
	var ignored, debugLog bool
	m := map[string]option{}
	add := func(op option, names ...string) {
		for _, n := range names {
			m[n] = op
		}
	}
	add(option{value: defs(&o.scenarios)}, "-s", "--scenarios")
	add(option{value: defs(&o.repositories)}, "-r", "--repository")
	add(option{flag: &o.debug}, "-d", "--debug")
	add(option{flag: &debugLog}, "-X", "--debug-logging")
	add(option{value: func(v string) error { return parseLevel(v, &o.logLevel) }}, "-l", "--log-level")
	add(option{value: func(v string) error { return parseGCPercent(v, &o.gcPercent) }}, "--gc-percent")
	add(option{value: func(v string) error { return parseSize(v, &o.memoryLimit) }}, "--memory-limit")
	add(option{flag: &o.help}, "-?", "--help")
	add(option{flag: &o.version}, "-V", "--version")
	add(option{group: &o.daemon, flag: &ignored}, "-D", "--daemon")
	add(option{group: &o.daemon, value: str(&o.host)}, "-H", "--host")
	add(option{group: &o.daemon, value: num(&o.port)}, "-P", "--port")
	add(option{group: &o.daemon, value: num(&o.threads)}, "-T", "--threads")
	add(option{group: &o.daemon, flag: &o.disableGUI}, "-G", "--disable-gui")
	add(option{group: &o.cli, value: str(&o.outputDir)}, "-o", "--output-directory")
	add(option{group: &o.cli, flag: &o.extractHTML}, "-h", "--html", "--extract-html")
	add(option{group: &o.cli, flag: &o.serializeInput}, "--serialize-report-input")
	add(option{group: &o.cli, value: str(&o.assertions)}, "-c", "--check-assertions")
	add(option{group: &o.cli, value: str(&o.postfix)}, "--report-postfix")
	add(option{group: &o.cli, value: str(&o.prefix)}, "--report-prefix")
	add(option{group: &o.cli, flag: &o.memoryStats}, "-m", "--memory-stats")
	add(option{group: &o.cli, flag: &o.print}, "-p", "--print")

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			o.files = append(o.files, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			o.files = append(o.files, a)
			continue
		}
		name, val, hasVal := a, "", false
		if strings.HasPrefix(a, "--") {
			name, val, hasVal = strings.Cut(a, "=")
		} else if len(a) > 2 {
			// Short options without value can be combined: -hp.
			op, ok := m[a[:2]]
			if !ok || op.flag == nil {
				return nil, fmt.Errorf("unknown option %s", a)
			}
			args[i] = "-" + a[2:]
			i--
			name = a[:2]
		}
		op, ok := m[name]
		if !ok {
			return nil, fmt.Errorf("unknown option %s", name)
		}
		if op.group != nil {
			*op.group = true
		}
		if op.flag != nil {
			if hasVal {
				return nil, fmt.Errorf("option %s has no value", name)
			}
			*op.flag = true
			continue
		}
		if !hasVal {
			if i++; i >= len(args) {
				return nil, fmt.Errorf("missing value for option %s", name)
			}
			val = args[i]
		}
		if err := op.value(val); err != nil {
			return nil, fmt.Errorf("invalid value %q for option %s: %w", val, name, err)
		}
	}
	if len(o.files) > 0 {
		o.cli = true
	}
	if debugLog {
		o.logLevel = slog.LevelDebug
	}
	if !o.help && !o.version && len(o.scenarios) == 0 {
		return nil, errors.New("missing required option --scenarios")
	}
	return o, o.checkGC()
}

func parseLevel(v string, l *slog.Level) error {
	levels := map[string]slog.Level{"OFF": levelOff, "ERROR": slog.LevelError, "WARN": slog.LevelWarn,
		"INFO": slog.LevelInfo, "DEBUG": slog.LevelDebug, "TRACE": slog.LevelDebug}
	x, ok := levels[strings.ToUpper(v)]
	if !ok {
		return errors.New("unknown log level")
	}
	*l = x
	return nil
}
