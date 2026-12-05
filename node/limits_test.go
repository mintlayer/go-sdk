// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package node_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mintlayer/go-sdk/node"
)

// TestResponseSizeCap pins the hostile-server memory bound: a reply larger
// than WithMaxResponseBytes fails with ErrResponseTooLarge instead of being
// buffered into memory.
func TestResponseSizeCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"` + strings.Repeat("x", 4096) + `"}`))
	}))
	defer srv.Close()

	c := node.New(srv.URL, node.WithMaxResponseBytes(1024))
	_, err := c.NodeVersion(context.Background())
	if !errors.Is(err, node.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got: %v", err)
	}

	// The same reply passes with a larger cap.
	c2 := node.New(srv.URL, node.WithMaxResponseBytes(1<<20))
	if _, err := c2.NodeVersion(context.Background()); err != nil {
		t.Fatalf("expected success with adequate cap, got: %v", err)
	}
}

// TestNodeOversizeTrailingBytesRejected pins that a reply whose first JSON
// value decodes within the cap but whose body exceeds it is REJECTED.
func TestNodeOversizeTrailingBytesRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":"1.2.3"}` + strings.Repeat("x", 4096)))
	}))
	defer srv.Close()

	c := node.New(srv.URL, node.WithMaxResponseBytes(1024))
	_, err := c.NodeVersion(context.Background())
	// The reply must be rejected either as over-cap (ErrResponseTooLarge) or
	// as trailing data after the capped decode (ErrProtocolViolation) — both
	// are fail-closed. Only a clean success would be the bug.
	if !errors.Is(err, node.ErrResponseTooLarge) && !errors.Is(err, node.ErrProtocolViolation) {
		t.Fatalf("expected over-cap rejection, got: %v", err)
	}
}

// TestRequestDeadlineFloor pins that a hung server cannot stall a call
// longer than the configured floor even when the caller's context has no
// deadline (the pre-fix unbounded-wait failure mode).
func TestRequestDeadlineFloor(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release // hang until the test finishes
	}))
	defer srv.Close()
	defer close(release)

	c := node.New(srv.URL, node.WithRequestTimeout(50*time.Millisecond))
	start := time.Now()
	if _, err := c.NodeVersion(context.Background()); err == nil {
		t.Fatal("expected timeout error from hung server")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("call was not bounded by the request floor: %v", elapsed)
	}
}

// TestExactCapReplySuccess pins the exact-cap boundary: a reply of exactly
// maxResponseBytes bytes is legal and must succeed; one byte more must fail
// with ErrResponseTooLarge.
func TestExactCapReplyBoundary(t *testing.T) {
	prefix := `{"jsonrpc":"2.0","id":1,"result":"`
	envelope := prefix + strings.Repeat("x", 1024-len(prefix)-2) + `"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(envelope))
	}))
	defer srv.Close()

	c := node.New(srv.URL, node.WithMaxResponseBytes(1024))
	if _, err := c.NodeVersion(context.Background()); err != nil {
		t.Fatalf("exact-cap reply must succeed, got: %v", err)
	}

	// One byte over the cap: rejected.
	over := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(envelope + "x"))
	}))
	defer over.Close()

	c2 := node.New(over.URL, node.WithMaxResponseBytes(1024))
	if _, err := c2.NodeVersion(context.Background()); !errors.Is(err, node.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge one byte over the cap, got: %v", err)
	}
}
