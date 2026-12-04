// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package wallet

import (
	"fmt"
	"strings"
)

// requireID rejects an empty required string argument (identifier, address,
// or hex payload) before an RPC call is made, so a caller mistake cannot
// round-trip to the daemon as a request that looks valid. kind is the
// parameter name reported in the error.
func requireID(kind, v string) error {
	if isBlank(v) {
		return fmt.Errorf("wallet: %s must not be empty", kind)
	}
	return nil
}

// requireOptionalID rejects a pointer string argument that is supplied but
// empty. Use it for parameters whose nil value is legitimately optional per
// docs/wallet.md; an explicit empty string is still invalid.
func requireOptionalID(kind string, v *string) error {
	if v != nil && isBlank(*v) {
		return fmt.Errorf("wallet: %s must not be empty", kind)
	}
	return nil
}

// emptyAmount reports whether a decoded Amount carries neither wire field,
// which per the Amount contract ("at least one of Atoms or Decimal must be
// set") means the daemon sent no value where one was required.
func emptyAmount(a Amount) bool {
	return isBlank(a.Atoms) && isBlank(a.Decimal)
}

// isBlank reports whether a required string value is absent or only
// whitespace. bech32 identifiers, hex payloads, and mnemonics never
// legitimately begin or end with whitespace, so trimming cannot reject a
// valid value while closing the whitespace bypass on empty checks.
func isBlank(v string) bool {
	return strings.TrimSpace(v) == ""
}

// missingField wraps ErrMissingData with the wire name of the reply field
// that was absent or empty, so errors.Is still matches the sentinel.
func missingField(field string) error {
	return fmt.Errorf("%w: %s", ErrMissingData, field)
}
