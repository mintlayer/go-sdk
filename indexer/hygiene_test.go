// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package indexer_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mintlayer/go-sdk/indexer"
)

// TestPerThousandRejectsNonFinite pins the numeric-seam guard: NaN, the two
// infinities, and hexadecimal float literals must be rejected instead of
// silently poisoning downstream ratio decisions.
func TestPerThousandRejectsNonFinite(t *testing.T) {
	for _, bad := range []string{`"NaN"`, `"nan"`, `"Inf"`, `"-Infinity"`, `"0x1p-2"`, `"1e400"`} {
		var p indexer.PerThousand
		if err := p.UnmarshalJSON([]byte(bad)); err == nil {
			t.Fatalf("expected rejection for %s", bad)
		}
	}
	var ok indexer.PerThousand
	for _, good := range []string{`35`, `"35"`, `"3.5%"`, `"-1.25"`} {
		if err := ok.UnmarshalJSON([]byte(good)); err != nil {
			t.Fatalf("unexpected rejection for %s: %v", good, err)
		}
	}
}

// TestPathEscaping pins that id-bearing paths are URL-escaped: a poisoned id
// with path syntax must not redirect the request to a different endpoint.
func TestPathEscaping(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	c := indexer.New(srv.URL)
	poisoned := "tok1abc/../other"
	if _, err := c.GetToken(context.Background(), poisoned); err != nil {
		// A well-formed server may 4xx the escaped id; that is fine. The pin
		// is on the path shape, not the reply.
		t.Logf("server replied: %v", err)
	}
	// PathEscape escapes the separators (dots themselves are legal in a path
	// segment): the traversal cannot cross into another endpoint path.
	if !strings.Contains(gotPath, "tok1abc%2F..%2Fother") {
		t.Fatalf("expected escaped separators in path, got: %q", gotPath)
	}

	// Same pin for every transaction getter: txID is escaped everywhere.
	for name, call := range map[string]func() error{
		"GetTransaction": func() error {
			_, err := c.GetTransaction(context.Background(), poisoned)
			return err
		},
		"GetTransactionMerklePath": func() error {
			_, err := c.GetTransactionMerklePath(context.Background(), poisoned)
			return err
		},
		"GetTransactionOutput": func() error {
			_, err := c.GetTransactionOutput(context.Background(), poisoned, 0)
			return err
		},
	} {
		gotPath = ""
		if err := call(); err != nil {
			t.Logf("%s: server replied: %v", name, err)
		}
		if !strings.Contains(gotPath, "tok1abc%2F..%2Fother") {
			t.Fatalf("%s: expected escaped separators in path, got: %q", name, gotPath)
		}
	}
}

// TestHTTPErrorStringTruncation pins that the rendered error truncates very
// long bodies (log-forging bound) while the Body field keeps the capped
// content.
func TestHTTPErrorStringTruncation(t *testing.T) {
	e := &indexer.HTTPError{
		StatusCode: 400,
		Body:       strings.Repeat("x", 4096),
		Message:    "Bad request",
		Kind:       indexer.ErrorKindBadRequest,
	}
	rendered := e.Error()
	if len(rendered) > 4096 {
		t.Fatalf("rendered error too long: %d", len(rendered))
	}
	if !strings.Contains(rendered, "...(truncated)") {
		t.Fatal("expected truncation marker")
	}
}
