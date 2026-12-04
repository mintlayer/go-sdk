// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package wallet_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mintlayer/go-sdk/wallet"
)

// rawBodyServer replies with an exact raw JSON body on every request.
func rawBodyServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
}

// TestStrictEnvelope pins the protocol-strictness contract: hostile,
// truncated, or non-conformant replies must surface as sentinel errors, never
// as silent success with zero-value data.
func TestStrictEnvelope(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		typed   bool
		wantErr error
	}{
		{
			name:    "missing result on typed call",
			body:    `{"jsonrpc":"2.0","id":1}`,
			typed:   true,
			wantErr: wallet.ErrNoResult,
		},
		{
			name:    "missing result on void call",
			body:    `{"jsonrpc":"2.0","id":1}`,
			typed:   false,
			wantErr: wallet.ErrNoResult,
		},
		{
			name:    "empty object",
			body:    `{}`,
			typed:   true,
			wantErr: wallet.ErrProtocolViolation,
		},
		{
			name:    "null result on typed call",
			body:    `{"jsonrpc":"2.0","id":1,"result":null}`,
			typed:   true,
			wantErr: wallet.ErrNullResult,
		},
		{
			name:  "null result on void call",
			body:  `{"jsonrpc":"2.0","id":1,"result":null}`,
			typed: false,
		},
		{
			name:    "string response id",
			body:    `{"jsonrpc":"2.0","id":"1","result":{}}`,
			typed:   true,
			wantErr: wallet.ErrProtocolViolation,
		},
		{
			name:    "top-level array envelope",
			body:    `[{"jsonrpc":"2.0","id":1,"result":{}}]`,
			typed:   true,
			wantErr: wallet.ErrProtocolViolation,
		},
		{
			name:    "response id mismatch",
			body:    `{"jsonrpc":"2.0","id":9,"result":{}}`,
			typed:   true,
			wantErr: wallet.ErrProtocolViolation,
		},
		{
			name:    "wrong protocol version",
			body:    `{"jsonrpc":"1.0","id":1,"result":{}}`,
			typed:   true,
			wantErr: wallet.ErrProtocolViolation,
		},
		{
			name:    "trailing data after response",
			body:    `{"jsonrpc":"2.0","id":1,"result":{}} {"jsonrpc":"2.0","id":2}`,
			typed:   true,
			wantErr: wallet.ErrProtocolViolation,
		},
		{
			name:  "valid typed call",
			body:  `{"jsonrpc":"2.0","id":1,"result":{"name":"w"}}`,
			typed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := rawBodyServer(t, tt.body)
			defer srv.Close()

			c := wallet.New(srv.URL)
			var err error
			if tt.typed {
				_, err = c.GetWalletInfo(context.Background())
			} else {
				err = c.CloseWallet(context.Background())
			}

			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("expected success, got error: %v", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected %v, got: %v", tt.wantErr, err)
			}
		})
	}
}
