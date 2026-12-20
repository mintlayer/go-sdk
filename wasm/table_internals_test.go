// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package mintlayer

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestVerifyTableInternals(t *testing.T) {
	ctx := context.Background()

	c, err := New(ctx)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Errorf("Client.Close: %v", err)
		}
	})

	// The externref table must pass verification without panicking.
	verifyTableInternals(c.mod, externrefTableIndex)

	// Table 0 is funcref, so verification must reject it.
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected verifyTableInternals to panic for table 0")
		}

		message := fmt.Sprint(r)
		if !strings.Contains(message, "expected externref") {
			t.Fatalf("unexpected panic message: %q", message)
		}
	}()

	verifyTableInternals(c.mod, 0)
}
