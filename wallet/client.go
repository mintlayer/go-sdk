// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

// Package wallet provides a JSON-RPC 2.0 client for the Mintlayer wallet daemon
// (wallet-rpc-daemon, default mainnet port 3034, testnet port 13034).
package wallet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// Sentinel errors returned when a daemon reply violates the JSON-RPC 2.0
// protocol. Test with errors.Is.
var (
	// ErrNoResult is returned when a success reply carries no result member.
	// An absent result would otherwise make hostile, truncated, or
	// non-conformant replies look like success with zero-value data.
	ErrNoResult = errors.New("jsonrpc: response has no result member")

	// ErrNullResult is returned when a method expecting data receives an
	// explicit null result. Decoding null into a typed out parameter would
	// silently produce zero values that feed application decisions.
	ErrNullResult = errors.New("jsonrpc: null result for a method expecting data")

	// ErrProtocolViolation is returned when the reply violates the protocol
	// in another way: wrong version, id mismatch, or trailing data.
	ErrProtocolViolation = errors.New("jsonrpc: protocol violation")

	// ErrResponseTooLarge is returned when a reply exceeds the client's
	// response size cap (WithMaxResponseBytes). Hostile or misbehaving
	// servers must not be able to drive the embedding application into
	// memory exhaustion with unbounded bodies.
	ErrResponseTooLarge = errors.New("wallet: response exceeds the size cap")

	// ErrMissingData is returned when a reply decodes successfully but omits
	// required data: a hostile, compromised, or truncated daemon can drop
	// fields, which would otherwise surface as nil pointers or zero values
	// that crash or mislead embedding applications. The error text names the
	// missing field, and errors.Is still matches the sentinel.
	ErrMissingData = errors.New("wallet: daemon reply is missing required data")
)

// boundedReader caps cumulative reads at remaining bytes, failing with
// ErrResponseTooLarge once the cap is hit so oversized replies surface as
// ErrResponseTooLarge instead of truncated-decode errors. A reply of exactly
// cap bytes decodes normally (the refused read probes the underlying stream:
// EOF at the boundary is legal, any byte means over-cap). Only ATTEMPTING to
// read past the cap fails.
type boundedReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

// drainPostValue verifies nothing follows the decoded JSON value. After a
// successful Decode this is fail-closed in every over-cap shape (see
// node/client.go for the full rationale).
func (b *boundedReader) drainPostValue(dec *json.Decoder) error {
	var rest bytes.Buffer
	if _, err := rest.ReadFrom(dec.Buffered()); err != nil {
		return fmt.Errorf("read buffered remainder: %w", err)
	}
	if n, err := io.Copy(&rest, io.LimitReader(b.r, int64(b.remaining)+1)); err != nil && err != io.EOF {
		return fmt.Errorf("read reply tail: %w", err)
	} else if n > int64(b.remaining) {
		// More data than the remaining budget: the reply is over-cap.
		return ErrResponseTooLarge
	}
	trimmed := bytes.TrimLeft(rest.Bytes(), " \t\r\n")
	if len(trimmed) > 0 {
		return fmt.Errorf("%w: trailing data after JSON-RPC response", ErrProtocolViolation)
	}
	return nil
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		// Distinguish true EOF (reply ended exactly at the cap — legal) from
		// over-cap data, by probing the underlying reader with a 1-byte
		// throwaway read. The probed byte is discarded and nothing retained.
		var probe [1]byte
		n, perr := b.r.Read(probe[:])
		if n > 0 || perr == nil {
			b.exceeded = true
			return 0, ErrResponseTooLarge
		}
		if perr == io.EOF {
			return 0, io.EOF
		}
		return 0, perr
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

// DefaultRequestTimeout is the deadline floor applied to wallet requests when
// the caller's context carries no deadline.
const DefaultRequestTimeout = 60 * time.Second

// DefaultMaxResponseBytes is the response size cap applied to every reply.
const DefaultMaxResponseBytes = 16 << 20 // 16 MiB

// nullResult matches a literal JSON null result value.
var nullResult = []byte("null")

// RPCError is returned when the wallet daemon replies with a JSON-RPC error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	msg := e.Message
	if len(msg) > 512 {
		runes := []rune(msg)
		if len(runes) > 512 {
			runes = runes[:512]
		}
		msg = strings.ToValidUTF8(string(runes), "\uFFFD") + "...(truncated)"
	}
	return fmt.Sprintf("RPC error %d: %s", e.Code, msg)
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// Client is a JSON-RPC 2.0 client for the Mintlayer wallet daemon.
type Client struct {
	endpoint         string
	httpClient       *http.Client
	username         string
	password         string
	idCounter        atomic.Uint64
	requestTimeout   time.Duration
	maxResponseBytes int64
}

// Option configures a Client.
type Option func(*Client)

// WithBasicAuth configures HTTP Basic Authentication credentials.
func WithBasicAuth(user, pass string) Option {
	return func(c *Client) {
		c.username = user
		c.password = pass
	}
}

// WithHTTPClient replaces the default HTTP client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		c.httpClient = hc
	}
}

// WithRequestTimeout sets the deadline floor applied to every request whose
// context carries no deadline. Unlike the http.Client timeout it survives
// WithHTTPClient: a hung or slow-dribbling server can never stall a call
// longer than this (set 0 to disable the floor).
func WithRequestTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.requestTimeout = d
	}
}

// WithMaxResponseBytes caps how many bytes of any single reply the client
// will read; replies beyond the cap fail with ErrResponseTooLarge.
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) {
		if n <= 0 {
			// A non-positive cap would fail every call; fall back to the
			// default so a misconfiguration cannot cause a total RPC outage.
			n = DefaultMaxResponseBytes
		}
		c.maxResponseBytes = n
	}
}

// WithTimeout sets a per-request timeout on the default HTTP client.
// Cannot be combined with WithHTTPClient — the last option applied wins.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.httpClient = &http.Client{Timeout: d}
	}
}

// New creates a Client targeting endpoint (e.g. "http://127.0.0.1:3034").
func New(endpoint string, opts ...Option) *Client {
	c := &Client{
		endpoint:         endpoint,
		httpClient:       &http.Client{Timeout: 30 * time.Second},
		requestTimeout:   DefaultRequestTimeout,
		maxResponseBytes: DefaultMaxResponseBytes,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// call executes a single JSON-RPC 2.0 request and unmarshals the result into
// out. Pass nil for out when the method returns nothing (the daemon is still
// expected to reply with an explicit result member, typically null).
//
// The reply is validated strictly: the response id must match the request id,
// the version must be "2.0", the result member must be present, and a typed
// call must not receive a null result. Violations return one of the sentinel
// errors above.
func (c *Client) call(ctx context.Context, method string, params, out any) error {
	id := c.idCounter.Add(1)
	req := rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}

	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}

	// Deadline floor: every request is bounded even when the caller passed a
	// context without a deadline and the HTTP client has no timeout.
	if _, ok := ctx.Deadline(); !ok && c.requestTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.requestTimeout)
		defer cancel()
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.username != "" {
		httpReq.SetBasicAuth(c.username, c.password)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	// Non-200 transports: some daemons and gateways pair 4xx/5xx with a
	// structured JSON-RPC error body (method not found, auth failure); decode
	// it when possible so callers keep *RPCError classification, and fall
	// back to a status error when the body is not usable. A hostile body
	// cannot smuggle success: the result member is only honored on 200.
	if resp.StatusCode >= 400 {
		eb := &boundedReader{r: resp.Body, remaining: c.maxResponseBytes}
		var errResp rpcResponse
		if err := json.NewDecoder(eb).Decode(&errResp); err == nil && errResp.Error != nil {
			return errResp.Error
		}
		return fmt.Errorf("wallet: daemon replied with HTTP status %d", resp.StatusCode)
	}

	br := &boundedReader{r: resp.Body, remaining: c.maxResponseBytes}
	var rpcResp rpcResponse
	dec := json.NewDecoder(br)
	if err := dec.Decode(&rpcResp); err != nil {
		if br.exceeded {
			return ErrResponseTooLarge
		}
		// Structurally invalid envelopes (string or out-of-range id, top-level
		// array, wrong result type) are deliberate protocol violations, not
		// transport failures, so they must be classifiable via errors.Is.
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return fmt.Errorf("%w: malformed response envelope", ErrProtocolViolation)
		}
		return fmt.Errorf("decode response: %w", err)
	}
	// Exactly one JSON value must make up the reply. Draining the remainder
	// is fail-closed in every over-cap shape (see node/client.go).
	if err := br.drainPostValue(dec); err != nil {
		return err
	}
	if rpcResp.JSONRPC != "2.0" {
		// The version value is attacker-controlled; do not echo it into logs.
		return fmt.Errorf("%w: unexpected jsonrpc version", ErrProtocolViolation)
	}
	if rpcResp.ID != id {
		return fmt.Errorf("%w: response id %d does not match request id %d", ErrProtocolViolation, rpcResp.ID, id)
	}
	if rpcResp.Error != nil {
		return rpcResp.Error
	}
	if len(rpcResp.Result) == 0 {
		return ErrNoResult
	}
	if out != nil {
		if bytes.Equal(rpcResp.Result, nullResult) {
			return ErrNullResult
		}
		if err := json.Unmarshal(rpcResp.Result, out); err != nil {
			return fmt.Errorf("unmarshal result: %w", err)
		}
	}
	return nil
}
