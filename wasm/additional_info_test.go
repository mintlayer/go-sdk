// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package mintlayer_test

import (
	"strings"
	"testing"

	mintlayer "github.com/mintlayer/go-sdk/wasm"
)

// TestZeroValueTxAdditionalInfo pins that the zero TxAdditionalInfo is valid:
// nil maps marshal as empty objects (not null), so witness signing works
// without the caller constructing explicit empty maps. Before the fix, the
// guest rejected the null-encoded JSON and every witness/signing path failed
// on the zero value.
func TestZeroValueTxAdditionalInfo(t *testing.T) {
	c := newClient(t)

	priv, err := c.MakePrivateKey()
	if err != nil {
		t.Fatalf("MakePrivateKey: %v", err)
	}
	pub, err := c.PublicKeyFromPrivateKey(priv)
	if err != nil {
		t.Fatalf("PublicKeyFromPrivateKey: %v", err)
	}
	addr, err := c.PubkeyToPubkeyHashAddress(pub, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("PubkeyToPubkeyHashAddress: %v", err)
	}
	srcID, err := c.EncodeOutpointSourceId(make([]byte, 32), mintlayer.SourceTransaction)
	if err != nil {
		t.Fatalf("EncodeOutpointSourceId: %v", err)
	}
	input, err := c.EncodeInputForUtxo(srcID, 0)
	if err != nil {
		t.Fatalf("EncodeInputForUtxo: %v", err)
	}
	output, err := c.EncodeOutputTransfer(mintlayer.NewAmount("100"), addr, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("EncodeOutputTransfer: %v", err)
	}
	tx, err := c.EncodeTransaction(input, output, 0)
	if err != nil {
		t.Fatalf("EncodeTransaction: %v", err)
	}
	utxos := append([]byte{1}, output...)

	// The zero value must be accepted: pre-fix, nil maps marshalled as JSON
	// null and the guest rejected the whole call. Signatures are randomized,
	// so only success is asserted, not byte equality across calls.
	zero, err := c.EncodeWitness(mintlayer.SigHashAll, priv, addr, tx, utxos, 0, mintlayer.TxAdditionalInfo{}, 1000, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("EncodeWitness with zero TxAdditionalInfo: %v", err)
	}
	if len(zero) == 0 {
		t.Fatal("expected non-empty witness for zero TxAdditionalInfo")
	}

	explicit, err := c.EncodeWitness(mintlayer.SigHashAll, priv, addr, tx, utxos, 0, mintlayer.TxAdditionalInfo{
		PoolInfo:  map[string]mintlayer.PoolInfo{},
		OrderInfo: map[string]mintlayer.OrderInfo{},
	}, 1000, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("EncodeWitness with explicit empty maps: %v", err)
	}
	if len(explicit) == 0 {
		t.Fatal("expected non-empty witness")
	}
}

// TestTxAdditionalInfoMarshalJSON pins the wire shape directly: nil maps must
// marshal as empty objects, never null.
func TestTxAdditionalInfoMarshalJSON(t *testing.T) {
	zero := mintlayer.TxAdditionalInfo{}
	got, err := zero.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	if string(got) != `{"pool_info":{},"order_info":{}}` {
		t.Fatalf("unexpected encoding: %s", got)
	}

	// Populated maps marshal their contents verbatim (guards the alias-type
	// marshal against dropping populated fields).
	populated := mintlayer.TxAdditionalInfo{
		PoolInfo: map[string]mintlayer.PoolInfo{
			"pool1": {StakerBalance: mintlayer.NewAmount("500")},
		},
		OrderInfo: map[string]mintlayer.OrderInfo{
			"ord1": {
				InitiallyAsked: mintlayer.SimpleCurrencyAmount{Atoms: "10"},
				AskBalance:     mintlayer.NewAmount("20"),
			},
		},
	}
	got, err = populated.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON populated: %v", err)
	}
	for _, want := range []string{`"pool1"`, `"500"`, `"ord1"`, `"10"`, `"20"`} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("populated encoding missing %s: %s", want, got)
		}
	}
}
