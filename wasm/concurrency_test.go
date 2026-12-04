// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package mintlayer_test

import (
	"fmt"
	"sync"
	"testing"

	mintlayer "github.com/mintlayer/go-sdk/wasm"
)

// TestConcurrentGuestAccess pins the concurrency contract: one Client shared
// across goroutines must serialize guest access correctly. Run with -race.
// Before the serialization fix, concurrent calls could interleave wasm heap
// allocations (writeBytes invoked the guest allocator outside the call lock)
// and swap per-call scratch state (lastErrMsg/lastJSON were read after the
// call lock was released), corrupting memory and swapping results between
// calls.
func TestConcurrentGuestAccess(t *testing.T) {
	c := newClient(t)

	const goroutines = 8
	const opsPerGoroutine = 25

	var wg sync.WaitGroup
	errs := make(chan error, goroutines*opsPerGoroutine)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < opsPerGoroutine; i++ {
				switch (id + i) % 4 {
				case 0:
					// key generation exercises the RNG host hook and guest malloc
					key, err := c.MakePrivateKey()
					if err != nil || len(key) == 0 {
						errs <- fmt.Errorf("MakePrivateKey: err=%v len=%d", err, len(key))
						return
					}
				case 1:
					// string marshalling across the boundary: writeString,
					// guest derivation, byte read-back and free
					// fixed valid BIP39 mnemonic; the point is concurrent
					// string marshalling, not derivation diversity
					const mnemonic = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"
					if _, err := c.MakeDefaultAccountPrivkey(mnemonic, mintlayer.Mainnet); err != nil {
						errs <- fmt.Errorf("MakeDefaultAccountPrivkey: %v", err)
						return
					}
				case 2:
					// amount conversion: guest call with scalar params and string read-back
					amt, err := c.FungibleTokenIssuanceFee(uint64(i)+1, mintlayer.Mainnet)
					if err != nil || amt.Atoms() == "" {
						errs <- fmt.Errorf("FungibleTokenIssuanceFee: err=%v atoms=%q", err, amt.Atoms())
						return
					}
				case 3:
					// timelock encoding: pure guest call with scalar params
					if _, err := c.EncodeLockForBlockCount(uint64(i) + 1); err != nil {
						errs <- fmt.Errorf("EncodeLockForBlockCount: %v", err)
						return
					}
					// NOTE: methods taking array parameters ([][]byte or []string,
					// e.g.
					// EncodeSignedTransactionIntent) are intentionally NOT mixed
					// into this storm: interleaving array-taking calls with other
					// calls is known to fail cleanly with a guest table-access
					// error on current wazero releases (upstream investigation
					// tracked as harvest finding WAZ-NEW-1). Serialize array-taking
					// calls at the application level. See the Client doc comment.
				}
			}
		}(g)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
