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
	"crypto"
	_ "crypto/md5"
	_ "crypto/sha1"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// DefaultDigestAlgorithm is the hash that identifies a document in a report
// unless another one is requested.
const DefaultDigestAlgorithm = "SHA-256"

var digests = map[string]crypto.Hash{
	"MD5":     crypto.MD5,
	"SHA-1":   crypto.SHA1,
	"SHA-256": crypto.SHA256,
	"SHA-384": crypto.SHA384,
	"SHA-512": crypto.SHA512,
}

// Input is a document to check. It is immutable and can be checked repeatedly
// and concurrently.
type Input struct {
	name      string
	content   []byte
	algorithm string
	hash      []byte
}

// NewInput creates an Input from content, which must not be modified
// afterwards. The name identifies the document in the report.
func NewInput(content []byte, name string) (*Input, error) {
	return NewInputDigest(content, name, DefaultDigestAlgorithm)
}

// NewInputDigest is NewInput with another digest algorithm: MD5, SHA-1,
// SHA-256, SHA-384 or SHA-512.
func NewInputDigest(content []byte, name, algorithm string) (*Input, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("input name must not be empty")
	}
	h, ok := digests[strings.ToUpper(algorithm)]
	if !ok {
		return nil, fmt.Errorf("digest algorithm %q is not available", algorithm)
	}
	d := h.New()
	d.Write(content)
	return &Input{name: name, content: content, algorithm: algorithm, hash: d.Sum(nil)}, nil
}

// ReadInput reads r to its end and creates an Input from the content.
func ReadInput(r io.Reader, name string) (*Input, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("can not read input %s: %w", name, err)
	}
	return NewInput(b, name)
}

// FileInput creates an Input from a file. Its name is the absolute path.
func FileInput(file string) (*Input, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	return NewInput(b, filepath.ToSlash(abs))
}

// Name returns the name that identifies the document in the report.
func (i *Input) Name() string { return i.name }

// DigestAlgorithm returns the name of the algorithm behind Hash.
func (i *Input) DigestAlgorithm() string { return i.algorithm }

// Hash returns the digest of the document's bytes.
func (i *Input) Hash() []byte { return append([]byte(nil), i.hash...) }

// BaseName returns the last path segment of the name without its extension;
// the names of output files are built from it.
func (i *Input) BaseName() string {
	n := path.Base(strings.ReplaceAll(i.name, `\`, "/"))
	return strings.TrimSuffix(n, path.Ext(n))
}
