// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package wallet_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mintlayer/go-sdk/wallet"
)

// TestWalletResponseSizeCap pins the hostile-server memory bound.
func TestWalletResponseSizeCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"name":"` + strings.Repeat("x", 4096) + `"}}`))
	}))
	defer srv.Close()

	c := wallet.New(srv.URL, wallet.WithMaxResponseBytes(1024))
	if _, err := c.GetWalletInfo(context.Background()); !errors.Is(err, wallet.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge, got: %v", err)
	}
}

// TestWalletHTTPStatusChecked pins that non-2xx transport statuses surface as
// errors naming the status, instead of being decoded as daemon truth.
func TestWalletHTTPStatusChecked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"name":"stale"}}`))
	}))
	defer srv.Close()

	c := wallet.New(srv.URL)
	if _, err := c.GetWalletInfo(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected a 502-naming error, got: %v", err)
	}
}

// TestWalletOversizeTrailingBytesRejected pins that a reply whose first JSON
// value decodes within the cap but whose body exceeds it is REJECTED: More()
// swallows reader errors, so without the explicit exceeded check the call
// would report success on some over-cap shapes.
func TestWalletOversizeTrailingBytesRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"name":"w"}}` + strings.Repeat("x", 4096)))
	}))
	defer srv.Close()

	c := wallet.New(srv.URL, wallet.WithMaxResponseBytes(1024))
	_, err := c.GetWalletInfo(context.Background())
	// Same dual-classification contract as the node test above.
	if !errors.Is(err, wallet.ErrResponseTooLarge) && !errors.Is(err, wallet.ErrProtocolViolation) {
		t.Fatalf("expected over-cap rejection, got: %v", err)
	}
}

// TestWalletRequestDeadlineFloor pins the deadline floor against a hung
// server with a context that has no deadline.
func TestWalletRequestDeadlineFloor(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	c := wallet.New(srv.URL, wallet.WithRequestTimeout(50*time.Millisecond))
	start := time.Now()
	if err := c.SyncWallet(context.Background()); err == nil {
		t.Fatal("expected timeout error from hung server")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("call was not bounded by the request floor: %v", elapsed)
	}
}

// TestWalletExactCapReplyBoundary pins the exact-cap boundary (see the node
// package test for the full rationale): a reply of exactly maxResponseBytes
// bytes must succeed; one byte more must fail with ErrResponseTooLarge.
func TestWalletExactCapReplyBoundary(t *testing.T) {
	prefix := `{"jsonrpc":"2.0","id":1,"result":{"name":"`
	envelope := prefix + strings.Repeat("x", 1024-len(prefix)-3) + `"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(envelope))
	}))
	defer srv.Close()

	c := wallet.New(srv.URL, wallet.WithMaxResponseBytes(1024))
	if _, err := c.GetWalletInfo(context.Background()); err != nil {
		t.Fatalf("exact-cap reply must succeed, got: %v", err)
	}

	over := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(envelope + "x"))
	}))
	defer over.Close()

	c2 := wallet.New(over.URL, wallet.WithMaxResponseBytes(1024))
	if _, err := c2.GetWalletInfo(context.Background()); !errors.Is(err, wallet.ErrResponseTooLarge) {
		t.Fatalf("expected ErrResponseTooLarge one byte over the cap, got: %v", err)
	}
}
