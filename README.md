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
- Of the generated documents, 75 reports differ: 21 malformed and 52
  schema-invalid documents in the messages (see above), and 2 documents in one
  warning. PEPPOL-EN16931-R120 is missing there because go-xslt 0.5.0 compares
  `xs:decimal` values with double precision, and the amounts differ in the 14th
  decimal place ([go-xslt#63](https://github.com/tim-riep/go-xslt/issues/63)).

All 100,000 invoices of the
[Sinabis 100k](https://huggingface.co/datasets/sinabis-group/sinabis-100k-synthetic-zugferd-xrechnung)
dataset (CC BY 4.0, not part of this repository) are acceptable for both, with
the same message codes in the reports. For the first 1,000 the text of the HTML
reports was compared too and is the same.

### Speed

The same 100,000 invoices (CII) on the command line, on an Apple M4 with 10
cores and 24 GB of memory:

| | go-einvoice-validator | KoSIT Validator 1.6.3, 10 runs of 10,000 |
|---|---|---|
| Total time | 425 s | 400 s |
| Invoices per second | 235 | 250 |
| CPU time per invoice | 35 ms | 7.8 ms |
| Peak memory | 280 MB | 2.4 GB |

Each was measured once, on battery power, so the total times are about equal.
The original checks one document after the other on the command line and keeps
all results in memory: with the default heap of 6 GB, a single run ran out of
memory after about 61,000 invoices.

This port needs about 4.5 times the CPU time and makes up for it by using all
cores. One known reason is that go-xslt 0.5.0 can not reuse compiled XML Schemas
([go-xslt#65](https://github.com/tim-riep/go-xslt/issues/65)), so they are
compiled again for each document. The daemons were not compared.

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
