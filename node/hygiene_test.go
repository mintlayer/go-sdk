// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package node_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mintlayer/go-sdk/node"
)

// TestTokensInfoLengthContract pins the daemon reply contract enforced by the
// SDK: one entry per requested id, same order. A short reply must error
// instead of shifting positions for callers that index the result by
// position.
func TestTokensInfoLengthContract(t *testing.T) {
	srv := rpcHandler(t, []map[string]any{{"token_id": "tok1"}})
	defer srv.Close()

	c := node.New(srv.URL)
	_, err := c.TokensInfo(context.Background(), []string{"tok1", "tok2"})
	if err == nil || !strings.Contains(err.Error(), "2 ids") {
		t.Fatalf("expected length-contract error, got: %v", err)
	}
}

// TestTokensInfoNullElementRejected pins the null-element rejection: a null
// entry inside the reply array must error with its position instead of
// decoding into a zero-value TokenInfo.
func TestTokensInfoNullElementRejected(t *testing.T) {
	srv := rpcHandler(t, []any{
		map[string]any{"token_id": "tok1"},
		nil,
	})
	defer srv.Close()

	c := node.New(srv.URL)
	_, err := c.TokensInfo(context.Background(), []string{"tok1", "tok2"})
	if err == nil || !strings.Contains(err.Error(), "position 1") {
		t.Fatalf("expected null-entry error at position 1, got: %v", err)
	}
}

// TestRPCErrorMessageTruncation pins that the rendered RPC error truncates
// very long daemon messages (log-forging bound).
func TestRPCErrorMessageTruncation(t *testing.T) {
	long := strings.Repeat("m", 4096)
	srv := rpcErrorHandler(t, -32000, long)
	defer srv.Close()

	c := node.New(srv.URL)
	_, err := c.NodeVersion(context.Background())
	if err == nil {
		t.Fatal("expected RPC error")
	}
	if len(err.Error()) > 4096 {
		t.Fatalf("rendered RPC error too long: %d", len(err.Error()))
	}
	if !strings.Contains(err.Error(), "...(truncated)") {
		t.Fatal("expected truncation marker")
	}
}
