// load POSTs the invoices of a file to a validator daemon in parallel and
// writes one line per invoice: id, status, recommendation, codes, microseconds.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	code   = regexp.MustCompile(`<(?:\w+:)?message\b[^>]*?\bcode="([^"]*)"`)
	accept = regexp.MustCompile(`<(?:\w+:)?accept[\s/>]`)
	reject = regexp.MustCompile(`<(?:\w+:)?reject[\s/>]`)
)

type doc struct {
	id   string
	body []byte
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func read(name string, limit int) (docs []doc) {
	f, err := os.Open(name)
	check(err)
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for limit == 0 || len(docs) < limit {
		h, err := r.ReadString('\n')
		if err == io.EOF && h == "" {
			break
		}
		check(err)
		id, size, _ := strings.Cut(strings.TrimSpace(h), " ")
		n, err := strconv.Atoi(size)
		check(err)
		b := make([]byte, n)
		_, err = io.ReadFull(r, b)
		check(err)
		docs = append(docs, doc{id, b})
	}
	return docs
}

func main() {
	url, in, out := os.Args[1], os.Args[2], os.Args[3]
	conc, err := strconv.Atoi(os.Args[4])
	check(err)
	limit, err := strconv.Atoi(os.Args[5])
	check(err)
	docs := read(in, limit)
	client := &http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: conc, DisableCompression: true}}
	lines := make([]string, len(docs))
	var next, failed atomic.Int64
	var wg sync.WaitGroup
	start := time.Now()
	for range conc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= len(docs) {
					return
				}
				d := docs[i]
				t := time.Now()
				status, rec, codes := "ERR", "none", []string{}
				var body []byte
				res, err := client.Post(url+"/"+d.id+".xml", "application/xml", bytes.NewReader(d.body))
				if err == nil {
					body, err = io.ReadAll(res.Body)
					res.Body.Close()
				}
				took := time.Since(t)
				if err == nil {
					status = strconv.Itoa(res.StatusCode)
				} else {
					failed.Add(1)
				}
				switch a, r := accept.Match(body), reject.Match(body); {
				case a && r:
					rec = "both"
				case a:
					rec = "accept"
				case r:
					rec = "reject"
				}
				for _, m := range code.FindAllSubmatch(body, -1) {
					codes = append(codes, string(m[1]))
				}
				slices.Sort(codes)
				lines[i] = fmt.Sprintf("%s\t%s\t%s\t%s\t%d", d.id, status, rec, strings.Join(codes, ","), took.Microseconds())
			}
		}()
	}
	wg.Wait()
	seconds := time.Since(start).Seconds()
	check(os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644))
	fmt.Printf("{\"n\": %d, \"seconds\": %.3f, \"failed\": %d}\n", len(docs), seconds, failed.Load())
}
