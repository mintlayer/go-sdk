// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package indexer_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mintlayer/go-sdk/indexer"
	"github.com/mintlayer/go-sdk/node"
	"github.com/mintlayer/go-sdk/wallet"
)

// TestIndexerResponseSizeCap pins the hostile-server memory bound on success
// replies.
func TestIndexerResponseSizeCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":null,"padding":"` + strings.Repeat("x", 4096) + `"}`))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL, indexer.WithMaxResponseBytes(1024))
	_, err := c.GetTip(context.Background())
	if !errors.Is(err, indexer.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got: %v", err)
	}
}

// TestIndexerErrorBodyCapped pins that a huge error body is retained in
// capped form: classification degrades to ErrorKindOther when the server
// pads the classified message away, but the body must never be unbounded.
func TestIndexerErrorBodyCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"Token not found","padding":"` + strings.Repeat("x", 1<<20) + `"}`))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL)
	_, err := c.GetToken(context.Background(), "tok1abc")
	var httpErr *indexer.HTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("expected *HTTPError, got: %v", err)
	}
	if len(httpErr.Body) > 4096+64 {
		t.Fatalf("error body retention not capped: %d bytes", len(httpErr.Body))
	}
	if !strings.HasPrefix(httpErr.Body, `{"error":"Token not found"`) {
		t.Fatalf("error body lost the classified prefix: %.100s", httpErr.Body)
	}
}

// TestIndexerErrorClassificationPinned pins that a non-padded classified
// error body still yields the typed kind (the cap must not break
// classification).
func TestIndexerErrorClassificationPinned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"Token not found"}`))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL)
	_, err := c.GetToken(context.Background(), "tok1abc")
	var httpErr *indexer.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Kind != indexer.ErrorKindTokenNotFound {
		t.Fatalf("expected ErrorKindTokenNotFound, got: %v", err)
	}
}

// TestIndexerRequestDeadlineFloor pins the deadline floor against a hung
// server with a context that has no deadline.
func TestIndexerRequestDeadlineFloor(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	c := indexer.New(srv.URL, indexer.WithRequestTimeout(50*time.Millisecond))
	start := time.Now()
	if _, err := c.GetTip(context.Background()); err == nil {
		t.Fatal("expected timeout error from hung server")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("call was not bounded by the request floor: %v", elapsed)
	}
}

// TestNodeWalletFloorSurvivesWithHTTPClient pins the GO-SDK-11 headline
// scenario: WithHTTPClient(&http.Client{}) removes the built-in timeout, and
// the floor must still bound the call (hung server, no context deadline).
func TestNodeWalletFloorSurvivesWithHTTPClient(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	nc := node.New(srv.URL, node.WithHTTPClient(&http.Client{}), node.WithRequestTimeout(50*time.Millisecond))
	if _, err := nc.NodeVersion(context.Background()); err == nil {
		t.Fatal("node: expected timeout error")
	}
	wc := wallet.New(srv.URL, wallet.WithHTTPClient(&http.Client{}), wallet.WithRequestTimeout(50*time.Millisecond))
	if err := wc.SyncWallet(context.Background()); err == nil {
		t.Fatal("wallet: expected timeout error")
	}
}

// TestIndexerTrailingDataSentinel pins the new sentinel: in-budget trailing
// bytes after the decoded value fail with ErrTrailingData.
func TestIndexerTrailingDataSentinel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":null} trailing-junk`))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL)
	_, err := c.GetTip(context.Background())
	if !errors.Is(err, indexer.ErrTrailingData) {
		t.Fatalf("expected ErrTrailingData, got: %v", err)
	}
}

// TestIndexerRawGetCapped pins the cap on the paginator's raw fetch path.
func TestIndexerRawGetCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, strings.NewReader(`{"items":[`+strings.Repeat(`{},`, 1<<16)+`{}]}`))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL, indexer.WithMaxResponseBytes(1024))
	pager := indexer.PoolsPager(c, indexer.WithMaxWalkPages(3))
	_, err := pager.NextPage(context.Background())
	if !errors.Is(err, indexer.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got: %v", err)
	}
}

// TestIndexerExactCapReplyBoundary pins the exact-cap boundary (see the node
// package test for the full rationale).
func TestIndexerExactCapReplyBoundary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":null,"padding":"` + strings.Repeat("x", 1024-44) + `"}`))
	}))
	defer srv.Close()

	c := indexer.New(srv.URL, indexer.WithMaxResponseBytes(1024))
	if _, err := c.GetTip(context.Background()); err != nil {
		t.Fatalf("exact-cap reply must succeed, got: %v", err)
	}
}
