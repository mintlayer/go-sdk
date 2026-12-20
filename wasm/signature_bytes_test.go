// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package mintlayer_test

import (
	"bytes"
	"testing"

	mintlayer "github.com/mintlayer/go-sdk/wasm"
)

func TestEncodeSignedTransactionIntentPreservesSignature(t *testing.T) {
	setup := newClient(t)

	priv, err := setup.MakePrivateKey()
	if err != nil {
		t.Fatalf("MakePrivateKey: %v", err)
	}

	pub, err := setup.PublicKeyFromPrivateKey(priv)
	if err != nil {
		t.Fatalf("PublicKeyFromPrivateKey: %v", err)
	}

	addr, err := setup.PubkeyToPubkeyHashAddress(pub, mintlayer.Mainnet)
	if err != nil {
		t.Fatalf("PubkeyToPubkeyHashAddress: %v", err)
	}

	srcID, err := setup.EncodeOutpointSourceId(
		make([]byte, 32),
		mintlayer.SourceTransaction,
	)
	if err != nil {
		t.Fatalf("EncodeOutpointSourceId: %v", err)
	}

	input, err := setup.EncodeInputForUtxo(srcID, 0)
	if err != nil {
		t.Fatalf("EncodeInputForUtxo: %v", err)
	}

	output, err := setup.EncodeOutputTransfer(
		mintlayer.NewAmount("100"),
		addr,
		mintlayer.Mainnet,
	)
	if err != nil {
		t.Fatalf("EncodeOutputTransfer: %v", err)
	}

	tx, err := setup.EncodeTransaction(input, output, 0)
	if err != nil {
		t.Fatalf("EncodeTransaction: %v", err)
	}

	txid, err := setup.GetTransactionID(tx, true)
	if err != nil {
		t.Fatalf("GetTransactionID: %v", err)
	}

	msg, err := setup.MakeTransactionIntentMessageToSign("hello", txid)
	if err != nil {
		t.Fatalf("MakeTransactionIntentMessageToSign: %v", err)
	}

	sig, err := setup.SignChallenge(priv, msg)
	if err != nil {
		t.Fatalf("SignChallenge: %v", err)
	}

	if len(sig) == 0 {
		t.Fatal("expected non-empty signature")
	}

	// Encode using separate fresh clients to isolate each call.
	realClient := newClient(t)

	// First call: exercise the global-object path.
	_, err = realClient.MakePrivateKey()
	if err != nil {
		t.Fatalf("MakePrivateKey before EncodeSignedTransactionIntent: %v", err)
	}

	// Second call: encode the signed transaction intent.
	realEncoded, err := realClient.EncodeSignedTransactionIntent(
		msg,
		[][]byte{sig},
	)
	if err != nil {
		t.Fatalf("EncodeSignedTransactionIntent with real signature: %v", err)
	}

	emptyClient := newClient(t)
	emptyEncoded, err := emptyClient.EncodeSignedTransactionIntent(
		msg,
		[][]byte{{}},
	)
	if err != nil {
		t.Fatalf("EncodeSignedTransactionIntent with empty signature: %v", err)
	}

	if bytes.Equal(realEncoded, emptyEncoded) {
		t.Fatal("encoded output is identical for real and empty signatures")
	}

	if !bytes.Contains(realEncoded, sig) {
		t.Fatal("encoded output does not contain the original signature bytes")
	}
}
func TestMakePrivateKeyTwiceOnSameClient(t *testing.T) {
	c := newClient(t)

	first, err := c.MakePrivateKey()
	if err != nil {
		t.Fatalf("first MakePrivateKey: %v", err)
	}

	second, err := c.MakePrivateKey()
	if err != nil {
		t.Fatalf("second MakePrivateKey: %v", err)
	}

	if bytes.Equal(first, second) {
		t.Fatal("expected two MakePrivateKey calls to return different keys")
	}
}
