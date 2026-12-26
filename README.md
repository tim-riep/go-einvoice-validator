# go-einvoice-validator

A validator for XML documents, above all electronic invoices such as
[XRechnung](https://xeinkauf.de/xrechnung/), written in Go: XML Schema and
Schematron, driven by a `scenarios.xml`. No Java, no cgo, one binary.

> ## Based on the KoSIT XML Validator
>
> **This project is a port of the [KoSIT XML Validator](https://github.com/itplr-kosit/validator)
> from Java to Go. Most of the ideas in it are not mine but KoSIT's:** the
> concept of scenarios, the processing model, the `scenarios.xml`, report input
> and assertion formats, the command line and the HTTP interface.
>
> The original is copyright 2017-2026 Koordinierungsstelle für IT-Standards
> (KoSIT) and licensed under the Apache License 2.0, as is this port. Ported
> files carry KoSIT's copyright and say that they were modified; see
> [NOTICE](NOTICE).
>
> This is **not an official KoSIT product**, and KoSIT neither endorses nor
> supports it. Where a legally or contractually relevant decision depends on the
> result, use the original. Please report problems with this port here, not to
> KoSIT.

XSLT 3.0, XPath 3.1 and XML Schema come from
[go-xslt](https://github.com/tim-riep/go-xslt).

## How it works

For each document the validator

1. parses it and computes its hash,
2. selects the one scenario whose `match` expression is true,
3. validates against the XML Schema of the scenario,
4. if that succeeded, runs its Schematron rules (compiled to XSLT),
5. creates a report with the report stylesheet of the scenario,
6. recommends to accept or reject the document: by the `acceptMatch` expression
   on the report or, without one, if there are neither schema errors nor failed
   asserts.

The validator contains no rules. They come from a configuration, for XRechnung
from [validator-configuration-xrechnung](https://github.com/itplr-kosit/validator-configuration-xrechnung/releases).
Configurations for the original work unchanged.

## Command line

```bash
go install github.com/tim-riep/go-einvoice-validator/cmd/go-einvoice-validator@latest
```

```bash
go-einvoice-validator -s scenarios.xml -r path/to/configuration -o reports -h invoice.xml
```

This writes `reports/invoice-report.xml` and, because of `-h`, the HTML report in
it. A directory stands for its `*.xml` files; without a file the document is read
from stdin. `--help` lists all options.

| Exit code | Meaning |
|---|---|
| 0 | all documents are acceptable |
| 1-253 | number of rejected documents (253: or more) |
| 254 | configuration or processing error |
| 255 | wrong command line |

## Daemon

```bash
go-einvoice-validator -s scenarios.xml -r path/to/configuration -D
```

| Request | Response |
|---|---|
| `POST /name.xml`, document as body | the report |
| `GET /` | a small web page to check documents (off with `-G`) |
| `GET /server/health` | state of the server |
| `GET /server/config` | the `scenarios.xml` |

The status is 200 for acceptable documents, 406 for rejected ones, 422 if the
document could not be processed, 400 without a document. The daemon listens on
`localhost:8080` (`-H`, `-P`). It has no authentication and no TLS: put a reverse
proxy in front of it before opening it to a network.

## Speed and memory

On the command line and as a daemon, two options set how much memory is used to
save CPU time:

| Option | Meaning |
|---|---|
| `--gc-percent n` | how much memory may be added before garbage is collected; higher is faster. Default: the environment variable `GOGC`, else 400 |
| `--memory-limit size` | soft limit such as `2GiB`: garbage is collected more often when memory use gets near it. Default: `GOMEMLIMIT`, else none |

`--gc-percent off` collects garbage only because of the limit, so it needs one. A
limit that is too low makes the program slow: 2,000 invoices took 4.2 s with 300 MiB
and 1.8 s with 600 MiB. Programs that use the library set this up themselves, with
`GOGC` and `GOMEMLIMIT` or package `runtime/debug`.

## Library

```go
cfg, err := validator.Load("scenarios.xml", validator.WithRepository("configuration"))
if err != nil {
	return err
}
check, err := validator.New(cfg)
if err != nil {
	return err
}
in, err := validator.FileInput("invoice.xml")
if err != nil {
	return err
}
res := check.Check(ctx, in)
if !res.Acceptable() {
	for _, v := range res.SchemaViolations() {
		fmt.Println(v)
	}
	for _, a := range res.FailedAsserts() {
		fmt.Println(a.ID, a.Location, a.Text)
	}
}
```

A `Check` is safe for concurrent use. `validator.Compile` takes a configuration
built in code (`validator.Definition`) instead of a file, and `daemon.Daemon`
offers the HTTP interface as an `http.Handler`.

## Security

Documents with a DOCTYPE are refused, which rules out external entities and
entity expansion. Schemas and stylesheets are read from the repository only, and
nothing is ever loaded from the network. `StrictLocal` allows all local files.
The configuration itself is trusted: use only configurations from a source you
trust.

## Differences from the original

- Messages of the XML, schema and XSLT processors are worded differently, and
  there can be a different number of them for the same mistake, sometimes with a
  different line. The verdict is what counts.
- The report input names `go-einvoice-validator` as engine, not the KoSIT Validator.
- There is no resolving mode that allows remote access and no hook for a custom
  one. In strict mode, imports within schemas are limited to the repository too.
- Match expressions with unbound prefixes, unknown functions or undefined
  variables are refused when loading.
- The exit code for a wrong command line is 255; the original returns 0 in some
  of these cases. The number of rejected documents is capped at 253.
- Documents are checked in parallel. stdin is read only if no file is given.
- Embedded HTML without `data-report-type` is saved as `name.html`, not
  `name-null.html`.
- The hash of a malformed document covers all of it; the original can stop at the
  mistake.
- The document reference is the plain absolute path, not URL-encoded.
- The daemon has its own, simpler web page.

### Comparison

Compared with KoSIT Validator 1.6.3 and the XRechnung 3.0.2 configuration of
2026-08-31, on the 86 documents of the XRechnung test suite and 1,376 generated
invoices with deliberate mistakes:

- The recommendation and the result of every step are the same for all 1,462
  documents.
- The 86 reports of the test suite are the same except for time and engine name.
- Of the generated documents, 73 reports differ: 21 malformed and 52
  schema-invalid documents, in the messages (see above).

All 100,000 invoices of the
[Sinabis 100k](https://huggingface.co/datasets/sinabis-group/sinabis-100k-synthetic-zugferd-xrechnung)
dataset (CC BY 4.0, not part of this repository) are acceptable for both, with
the same message codes in the reports. For the first 1,000 the text of the HTML
reports was compared too and is the same.

### Speed

The same 100,000 invoices (CII), on an Apple M4 with 10 cores and 24 GB of
memory, this port with go-xslt 0.5.3. In short: this port is much faster on the
command line and needs less memory. As a server both are close: this port was faster
over the whole run, the original once it had warmed up.

On the command line:

| | go-einvoice-validator | KoSIT Validator 1.6.3, 10 runs of 10,000 |
|---|---|---|
| Total time | 74 s | 400 s |
| Invoices per second | 1,343 | 250 |
| CPU time per invoice | 5.2 ms | 7.8 ms |
| Peak memory | 460 MB | 2.4 GB |

The original checks one document after the other on the command line and keeps
all results in memory: with the default heap of 6 GB, a single run ran out of
memory after about 61,000 invoices.

This port is about 5 times as fast here, mainly because it uses all cores.

As a daemon, both with 10 threads and 10 parallel requests from a client on the
same machine:

| | go-einvoice-validator | KoSIT Validator 1.6.3 |
|---|---|---|
| Total time | 62 s | 68 s |
| Invoices per second | 1,609 | 1,462 |
| Invoices per second, second half | 1,495 | 1,656 |
| CPU time per invoice | 4.9 ms | 5.7 ms |
| Median response time | 5.2 ms | 5.9 ms |
| Peak memory | 373 MB | 1.0 GB |

The figures of the original include the time the JVM needs to warm up. In the second
half of the run it was about 11% faster than this port. Both accepted all invoices.

Each was measured once, on battery power, this port with its default settings, so
small differences mean little. A lower `--gc-percent` saves memory and costs time:
with go-xslt 0.5.1 and 20 parallel requests, the daemon needed 175 MB and 133 s with
100, and 593 MB and 95 s with the default of 400.

## Development

```bash
go test -race ./...
```

The fixtures in `testdata/` are KoSIT's.

## License

[Apache License 2.0](LICENSE). Copyright 2017-2026 Koordinierungsstelle für
IT-Standards (KoSIT), copyright 2026 Tim Riep. See [NOTICE](NOTICE) for the
origin of the parts and [THIRD-PARTY-LICENSES.md](THIRD-PARTY-LICENSES.md) for
the libraries in the binary.
