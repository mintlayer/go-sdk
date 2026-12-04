// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package mintlayer_test

import (
	"encoding/json"
	"testing"

	mintlayer "github.com/mintlayer/go-sdk/wasm"
)

// TestDecodeSignedTransactionRoundTrip pins the canonical flow: a transaction
// built end-to-end with the SDK's own APIs (key generation, input/output
// encoding, signing) must decode again through DecodeSignedTransactionToJS.
// Before the wazero upgrade this exact flow crashed the whole process with a
// fatal runtime fault inside the guest engine (the decode path exercised
// reentrant host callbacks that v1.8 could not handle); a crash cannot be
// caught by a test failure, so this test exists to make the regression loud.
func TestDecodeSignedTransactionRoundTrip(t *testing.T) {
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
	info := mintlayer.TxAdditionalInfo{
		PoolInfo:  map[string]mintlayer.PoolInfo{},
		OrderInfo: map[string]mintlayer.OrderInfo{},
	}
	witness, err := c.EncodeWitness(mintlayer.SigHashAll, priv, addr, tx, utxos, 0, info, 1000, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("EncodeWitness: %v", err)
	}
	signed, err := c.EncodeSignedTransaction(tx, witness)
	if err != nil {
		t.Fatalf("EncodeSignedTransaction: %v", err)
	}

	// txid must also be derivable from the signed bytes
	txid, err := c.GetTransactionID(signed, false)
	if err != nil {
		t.Fatalf("GetTransactionID: %v", err)
	}
	if len(txid) != 64 {
		t.Fatalf("expected 64-hex-char transaction id, got %q (%d chars)", txid, len(txid))
	}

	decoded, err := c.DecodeSignedTransactionToJS(signed, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("DecodeSignedTransactionToJS: %v", err)
	}
	if len(decoded) == 0 {
		t.Fatal("expected non-empty decoded JSON")
	}
	var probe struct {
		Transaction map[string]json.RawMessage `json:"transaction"`
	}
	if err := json.Unmarshal(decoded, &probe); err != nil {
		t.Fatalf("decoded output is not JSON: %v (%.100s)", err, decoded)
	}
	if _, ok := probe.Transaction["V1"]; !ok {
		t.Fatalf("decoded transaction missing V1 payload: %.200s", decoded)
	}
}
