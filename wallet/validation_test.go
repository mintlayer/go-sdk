// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

package wallet_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mintlayer/go-sdk/wallet"
)

// rawResultServer replies with result set to the exact raw JSON, so fixtures
// can express null, field-absent, and field-empty shapes precisely.
func rawResultServer(t *testing.T, raw string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID uint64 `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		resp := map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  json.RawMessage(raw),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

// neverContactedServer fails the test if the client sends it any request. It
// backs the empty-argument tests: required-argument validation must reject
// client-side, before any RPC call is made.
func neverContactedServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Errorf("server must not be contacted: empty required argument must be rejected client-side")
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
}

// TestMissingRequiredReplyData pins that hostile daemon replies — null,
// absent, or empty required fields — surface as errors matching
// wallet.ErrMissingData instead of success with nil pointers or zero values.
func TestMissingRequiredReplyData(t *testing.T) {
	tests := []struct {
		name   string
		result string
		call   func(c *wallet.Client) error
	}{
		{
			name:   "GetPoolBalance null balance",
			result: `{"balance":null}`,
			call: func(c *wallet.Client) error {
				_, err := c.GetPoolBalance(context.Background(), 0, "pool1abc")
				return err
			},
		},
		{
			name:   "GetPoolBalance absent balance",
			result: `{}`,
			call: func(c *wallet.Client) error {
				_, err := c.GetPoolBalance(context.Background(), 0, "pool1abc")
				return err
			},
		},
		{
			name:   "GetPoolBalance amount with neither field",
			result: `{"balance":{}}`,
			call: func(c *wallet.Client) error {
				_, err := c.GetPoolBalance(context.Background(), 0, "pool1abc")
				return err
			},
		},
		{
			name:   "GetStakingStatus empty status",
			result: `""`,
			call: func(c *wallet.Client) error {
				_, err := c.GetStakingStatus(context.Background(), 0)
				return err
			},
		},
		{
			name:   "CreateWallet reply without generated mnemonic",
			result: `{}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{Path: "/tmp/w.db"})
				return err
			},
		},
		{
			name:   "CreateWallet generated mnemonic without content",
			result: `{"mnemonic":{"type":"NewlyGenerated"}}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{Path: "/tmp/w.db"})
				return err
			},
		},
		{
			name:   "CreateWallet generated mnemonic with null content",
			result: `{"mnemonic":{"type":"NewlyGenerated","content":null}}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{Path: "/tmp/w.db"})
				return err
			},
		},
		{
			// The daemon-reported type is attacker-controlled: content is
			// required regardless of the type value when the caller supplied
			// no mnemonic.
			name:   "CreateWallet UserProvided type without content",
			result: `{"mnemonic":{"type":"UserProvided"}}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{Path: "/tmp/w.db"})
				return err
			},
		},
		{
			name:   "GetStakingStatus whitespace status",
			result: `" "`,
			call: func(c *wallet.Client) error {
				_, err := c.GetStakingStatus(context.Background(), 0)
				return err
			},
		},
		{
			name:   "InspectTransaction fees object present but empty",
			result: `{"stats":{"input_count":1,"signature_count":1},"fees":{}}`,
			call: func(c *wallet.Client) error {
				_, err := c.InspectTransaction(context.Background(), "aabb")
				return err
			},
		},
		{
			name:   "CreateWallet mnemonic content whitespace only",
			result: `{"mnemonic":{"type":"NewlyGenerated","content":{"mnemonic":"   "}}}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{Path: "/tmp/w.db"})
				return err
			},
		},
		{
			name:   "CreateWallet generated mnemonic with empty phrase",
			result: `{"mnemonic":{"type":"NewlyGenerated","content":{"mnemonic":""}}}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{Path: "/tmp/w.db"})
				return err
			},
		},
		{
			name:   "BestBlock absent id",
			result: `{"height":42000}`,
			call: func(c *wallet.Client) error {
				_, err := c.BestBlock(context.Background())
				return err
			},
		},
		{
			name:   "NewAddress empty address",
			result: `{"address":""}`,
			call: func(c *wallet.Client) error {
				_, err := c.NewAddress(context.Background(), 0)
				return err
			},
		},
		{
			name:   "NewAddress absent address",
			result: `{}`,
			call: func(c *wallet.Client) error {
				_, err := c.NewAddress(context.Background(), 0)
				return err
			},
		},
		{
			name:   "ShowReceiveAddresses entry without address",
			result: `[{"used":false}]`,
			call: func(c *wallet.Client) error {
				_, err := c.ShowReceiveAddresses(context.Background(), 0)
				return err
			},
		},
		{
			name:   "RevealPublicKey empty public_key_hex",
			result: `{"public_key_hex":""}`,
			call: func(c *wallet.Client) error {
				_, err := c.RevealPublicKey(context.Background(), 0, "tmltool1abc")
				return err
			},
		},
		{
			name:   "AddressSend absent tx_id",
			result: `{"broadcasted":true}`,
			call: func(c *wallet.Client) error {
				_, err := c.AddressSend(context.Background(), wallet.SendParams{Address: "tmltool1dest"})
				return err
			},
		},
		{
			name:   "SubmitTransaction absent tx_id",
			result: `{}`,
			call: func(c *wallet.Client) error {
				_, err := c.SubmitTransaction(context.Background(), "cafebabe", false)
				return err
			},
		},
		{
			name:   "ComposeTransaction absent hex",
			result: `{"fees":{"coins":{"atoms":"1"}}}`,
			call: func(c *wallet.Client) error {
				_, err := c.ComposeTransaction(context.Background(), wallet.ComposeParams{})
				return err
			},
		},
		{
			name:   "SignRawTransaction absent hex",
			result: `{"current_signatures":[]}`,
			call: func(c *wallet.Client) error {
				_, err := c.SignRawTransaction(context.Background(), 0, "unsigned01")
				return err
			},
		},
		{
			name:   "InspectTransaction absent fees",
			result: `{"stats":{"num_inputs":1,"total_signatures":1}}`,
			call: func(c *wallet.Client) error {
				_, err := c.InspectTransaction(context.Background(), "cafebabe")
				return err
			},
		},
		{
			name:   "InspectTransaction null fees",
			result: `{"stats":{"num_inputs":1},"fees":null}`,
			call: func(c *wallet.Client) error {
				_, err := c.InspectTransaction(context.Background(), "cafebabe")
				return err
			},
		},
		{
			name:   "ListTransactionsByAddress entry without id",
			result: `[{"height":100}]`,
			call: func(c *wallet.Client) error {
				_, err := c.ListTransactionsByAddress(context.Background(), 0, nil, 20)
				return err
			},
		},
		{
			name:   "CreateStakePool absent tx_id",
			result: `{"broadcasted":true}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateStakePool(context.Background(), wallet.CreatePoolParams{
					Amount:                 wallet.Amount{Atoms: "1"},
					CostPerBlock:           wallet.Amount{Atoms: "1"},
					MarginRatioPerThousand: "100",
					DecommissionAddress:    "tmltool1decom",
				})
				return err
			},
		},
		{
			name:   "ListOwnedPools entry without pool_id",
			result: `[{"pledge":{"atoms":"40000000000000"}}]`,
			call: func(c *wallet.Client) error {
				_, err := c.ListOwnedPools(context.Background(), 0)
				return err
			},
		},
		{
			name:   "CreateDelegation absent delegation_id",
			result: `{"tx_id":"dtx1"}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateDelegation(context.Background(), wallet.CreateDelegationParams{
					Address: "tmltool1owner",
					PoolID:  "pool1abc",
				})
				return err
			},
		},
		{
			name:   "ListDelegations entry without delegation_id",
			result: `[{"pool_id":"pool1abc"}]`,
			call: func(c *wallet.Client) error {
				_, err := c.ListDelegations(context.Background(), 0)
				return err
			},
		},
		{
			name:   "IssueToken absent token_id",
			result: `{"tx_id":"issue01"}`,
			call: func(c *wallet.Client) error {
				_, err := c.IssueToken(context.Background(), wallet.IssueTokenParams{
					DestinationAddress: "tmltool1auth",
				})
				return err
			},
		},
		{
			name:   "CreateOrder absent order_id",
			result: `{"tx_id":"otx1"}`,
			call: func(c *wallet.Client) error {
				_, err := c.CreateOrder(context.Background(), wallet.CreateOrderParams{
					Ask:             wallet.OutputValue{Coin: true, Amount: wallet.Amount{Atoms: "1"}},
					Give:            wallet.OutputValue{Coin: true, Amount: wallet.Amount{Atoms: "2"}},
					ConcludeAddress: "tmltool1conclude",
				})
				return err
			},
		},
		{
			name: "ListOwnOrders live order without existing_order_data",
			result: `[{"order_id":"ord1",` +
				`"initially_asked":{"type":"Coin","content":{"amount":{"atoms":"1"}}},` +
				`"initially_given":{"type":"Coin","content":{"amount":{"atoms":"2"}}},` +
				`"existing_order_data":null,"is_marked_as_concluded_in_wallet":false}]`,
			call: func(c *wallet.Client) error {
				_, err := c.ListOwnOrders(context.Background(), 0)
				return err
			},
		},
		{
			name:   "ListAllActiveOrders entry without order_id",
			result: `[{"ask_balance":{"atoms":"1"}}]`,
			call: func(c *wallet.Client) error {
				_, err := c.ListAllActiveOrders(context.Background(), wallet.ListOrdersParams{Account: 0})
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := rawResultServer(t, tt.result)
			defer srv.Close()

			c := wallet.New(srv.URL)
			err := tt.call(c)
			if err == nil {
				t.Fatal("expected error for missing required reply data, got nil")
			}
			if !errors.Is(err, wallet.ErrMissingData) {
				t.Fatalf("expected ErrMissingData, got: %v", err)
			}
		})
	}
}

// TestCreateWallet_UserSuppliedMnemonicNeedsNoReplyMnemonic pins the
// conditional rule: when the caller supplied the mnemonic, the daemon may
// omit it from the reply (docs/wallet.md, CreateWallet).
func TestCreateWallet_UserSuppliedMnemonicNeedsNoReplyMnemonic(t *testing.T) {
	srv := rawResultServer(t, `{}`)
	defer srv.Close()

	c := wallet.New(srv.URL)
	supplied := "word1 word2 word3 word4 word5 word6 word7 word8 word9 word10 word11 word12"
	got, err := c.CreateWallet(context.Background(), wallet.CreateWalletParams{
		Path:     "/tmp/w.db",
		Mnemonic: &supplied,
	})
	if err != nil {
		t.Fatalf("CreateWallet with user-supplied mnemonic: %v", err)
	}
	if got.Mnemonic != nil {
		t.Errorf("expected absent reply mnemonic to pass through as nil, got %+v", got.Mnemonic)
	}
}

// TestEmptyRequiredArgumentsRejectedWithoutRPC pins that empty required
// identifier arguments fail client-side with an error mentioning the
// parameter, without any request reaching the daemon.
func TestEmptyRequiredArgumentsRejectedWithoutRPC(t *testing.T) {
	srv := neverContactedServer(t)
	defer srv.Close()

	c := wallet.New(srv.URL)
	ctx := context.Background()
	addr := "tmltool1dest"

	tests := []struct {
		name string
		call func() error
	}{
		{"CreateWallet empty path", func() error {
			_, err := c.CreateWallet(ctx, wallet.CreateWalletParams{})
			return err
		}},
		{"RecoverWallet empty path", func() error {
			return c.RecoverWallet(ctx, wallet.RecoverWalletParams{Mnemonic: "word1"})
		}},
		{"RecoverWallet empty mnemonic", func() error {
			return c.RecoverWallet(ctx, wallet.RecoverWalletParams{Path: "/tmp/w.db"})
		}},
		{"OpenWallet empty path", func() error {
			return c.OpenWallet(ctx, "", "pass")
		}},
		{"CreateAccount empty name", func() error {
			_, err := c.CreateAccount(ctx, "")
			return err
		}},
		{"RevealPublicKey empty address", func() error {
			_, err := c.RevealPublicKey(ctx, 0, "")
			return err
		}},
		{"AddressSend empty address", func() error {
			_, err := c.AddressSend(ctx, wallet.SendParams{})
			return err
		}},
		{"TokenSend empty tokenID", func() error {
			_, err := c.TokenSend(ctx, wallet.TokenSendParams{Address: addr})
			return err
		}},
		{"TokenSend empty address", func() error {
			_, err := c.TokenSend(ctx, wallet.TokenSendParams{TokenID: "tok1abc"})
			return err
		}},
		{"SendToken empty tokenID", func() error {
			_, err := c.SendToken(ctx, wallet.TokenSendParams{Address: addr})
			return err
		}},
		{"SendToken empty address", func() error {
			_, err := c.SendToken(ctx, wallet.TokenSendParams{TokenID: "tok1abc"})
			return err
		}},
		{"SweepSpendable empty destinationAddress", func() error {
			_, err := c.SweepSpendable(ctx, wallet.SweepParams{All: true})
			return err
		}},
		{"SpendUTXO empty outputAddress", func() error {
			_, err := c.SpendUTXO(ctx, wallet.UTXOSpendParams{})
			return err
		}},
		{"SignRawTransaction empty rawTx", func() error {
			_, err := c.SignRawTransaction(ctx, 0, "")
			return err
		}},
		{"InspectTransaction empty txHex", func() error {
			_, err := c.InspectTransaction(ctx, "")
			return err
		}},
		{"SubmitTransaction empty txHex", func() error {
			_, err := c.SubmitTransaction(ctx, "", false)
			return err
		}},
		{"SubmitTransaction whitespace txHex", func() error {
			_, err := c.SubmitTransaction(ctx, "   ", false)
			return err
		}},
		{"ListTransactionsByAddress empty address", func() error {
			empty := ""
			_, err := c.ListTransactionsByAddress(ctx, 0, &empty, 20)
			return err
		}},
		{"GetTransaction empty txID", func() error {
			_, err := c.GetTransaction(ctx, 0, "")
			return err
		}},
		{"AbandonTransaction empty txID", func() error {
			return c.AbandonTransaction(ctx, 0, "")
		}},
		{"DepositData empty dataHex", func() error {
			_, err := c.DepositData(ctx, 0, "")
			return err
		}},
		{"CreateStakePool empty decommissionAddress", func() error {
			_, err := c.CreateStakePool(ctx, wallet.CreatePoolParams{MarginRatioPerThousand: "100"})
			return err
		}},
		{"CreateStakePool empty marginRatioPerThousand", func() error {
			_, err := c.CreateStakePool(ctx, wallet.CreatePoolParams{DecommissionAddress: addr})
			return err
		}},
		{"DecommissionStakePool empty poolID", func() error {
			_, err := c.DecommissionStakePool(ctx, wallet.DecommissionParams{OutputAddress: addr})
			return err
		}},
		{"DecommissionStakePool empty outputAddress", func() error {
			_, err := c.DecommissionStakePool(ctx, wallet.DecommissionParams{PoolID: "pool1abc"})
			return err
		}},
		{"GetPoolBalance empty poolID", func() error {
			_, err := c.GetPoolBalance(ctx, 0, "")
			return err
		}},
		{"CreateDelegation empty address", func() error {
			_, err := c.CreateDelegation(ctx, wallet.CreateDelegationParams{PoolID: "pool1abc"})
			return err
		}},
		{"CreateDelegation empty poolID", func() error {
			_, err := c.CreateDelegation(ctx, wallet.CreateDelegationParams{Address: addr})
			return err
		}},
		{"DelegateStaking empty delegationID", func() error {
			_, err := c.DelegateStaking(ctx, wallet.DelegateParams{Amount: wallet.Amount{Atoms: "1"}})
			return err
		}},
		{"WithdrawFromDelegation empty address", func() error {
			_, err := c.WithdrawFromDelegation(ctx, wallet.WithdrawParams{DelegationID: "deleg1abc"})
			return err
		}},
		{"WithdrawFromDelegation empty delegationID", func() error {
			_, err := c.WithdrawFromDelegation(ctx, wallet.WithdrawParams{Address: addr})
			return err
		}},
		{"IssueToken empty destinationAddress", func() error {
			_, err := c.IssueToken(ctx, wallet.IssueTokenParams{})
			return err
		}},
		{"IssueNFT empty destinationAddress", func() error {
			_, err := c.IssueNFT(ctx, wallet.IssueNFTParams{})
			return err
		}},
		{"MintTokens empty tokenID", func() error {
			_, err := c.MintTokens(ctx, wallet.MintParams{Address: addr})
			return err
		}},
		{"MintTokens empty address", func() error {
			_, err := c.MintTokens(ctx, wallet.MintParams{TokenID: "tok1abc"})
			return err
		}},
		{"UnmintTokens empty tokenID", func() error {
			_, err := c.UnmintTokens(ctx, wallet.UnmintParams{})
			return err
		}},
		{"LockTokenSupply empty tokenID", func() error {
			_, err := c.LockTokenSupply(ctx, wallet.LockSupplyParams{})
			return err
		}},
		{"FreezeToken empty tokenID", func() error {
			_, err := c.FreezeToken(ctx, wallet.FreezeParams{})
			return err
		}},
		{"UnfreezeToken empty tokenID", func() error {
			_, err := c.UnfreezeToken(ctx, wallet.UnfreezeParams{})
			return err
		}},
		{"ChangeTokenAuthority empty tokenID", func() error {
			_, err := c.ChangeTokenAuthority(ctx, wallet.ChangeAuthorityParams{Address: addr})
			return err
		}},
		{"ChangeTokenAuthority empty address", func() error {
			_, err := c.ChangeTokenAuthority(ctx, wallet.ChangeAuthorityParams{TokenID: "tok1abc"})
			return err
		}},
		{"CreateOrder empty concludeAddress", func() error {
			_, err := c.CreateOrder(ctx, wallet.CreateOrderParams{
				Ask:  wallet.OutputValue{Coin: true, Amount: wallet.Amount{Atoms: "1"}},
				Give: wallet.OutputValue{Coin: true, Amount: wallet.Amount{Atoms: "2"}},
			})
			return err
		}},
		{"ConcludeOrder empty orderID", func() error {
			_, err := c.ConcludeOrder(ctx, wallet.ConcludeOrderParams{})
			return err
		}},
		{"ConcludeOrder empty outputAddress", func() error {
			_, err := c.ConcludeOrder(ctx, wallet.ConcludeOrderParams{
				OrderID:       "ord1",
				OutputAddress: new(string),
			})
			return err
		}},
		{"FillOrder empty orderID", func() error {
			_, err := c.FillOrder(ctx, wallet.FillOrderParams{FillAmount: wallet.Amount{Atoms: "1"}})
			return err
		}},
		{"FillOrder empty fillAmount", func() error {
			_, err := c.FillOrder(ctx, wallet.FillOrderParams{OrderID: "ord1"})
			return err
		}},
		{"FillOrder empty outputAddress", func() error {
			addr := new(string)
			_, err := c.FillOrder(ctx, wallet.FillOrderParams{OrderID: "ord1", FillAmount: wallet.Amount{Atoms: "1"}, OutputAddress: addr})
			return err
		}},
		{"FreezeOrder empty orderID", func() error {
			_, err := c.FreezeOrder(ctx, wallet.FreezeOrderParams{})
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil {
				t.Fatal("expected error for empty required argument, got nil")
			}
		})
	}
}

// TestEmptyArgumentErrorNamesParameter pins that the guard error names the
// offending parameter so callers can find the mistake.
func TestEmptyArgumentErrorNamesParameter(t *testing.T) {
	srv := neverContactedServer(t)
	defer srv.Close()

	c := wallet.New(srv.URL)
	_, err := c.GetPoolBalance(context.Background(), 0, "")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if want := "poolID"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not mention parameter %q", err, want)
	}
}

// TestOptionalArgumentsStillAccepted pins that legitimately optional
// arguments (docs/wallet.md) are not rejected by the empty-argument guards.
func TestOptionalArgumentsStillAccepted(t *testing.T) {
	ctx := context.Background()

	// Void calls: any present result member is accepted.
	voidSrv := rpcHandler(t, nil)
	defer voidSrv.Close()
	voidClient := wallet.New(voidSrv.URL)

	// Send-shaped results for ConcludeOrder/FillOrder/SweepSpendable.
	sendSrv := rpcHandler(t, wallet.SendResult{TxID: "tx1opt", Broadcasted: true})
	defer sendSrv.Close()
	sendClient := wallet.New(sendSrv.URL)

	// Transaction listings for ListTransactionsByAddress.
	listSrv := rpcHandler(t, []wallet.WalletTx{{ID: "tx1opt", Height: 1}})
	defer listSrv.Close()
	listClient := wallet.New(listSrv.URL)

	// Minimal object result for CreateWallet with a caller-supplied mnemonic.
	createSrv := rpcHandler(t, map[string]any{})
	defer createSrv.Close()
	createClient := wallet.New(createSrv.URL)

	// OpenWallet: empty password is documented for unencrypted wallets.
	if err := voidClient.OpenWallet(ctx, "/tmp/w.db", ""); err != nil {
		t.Errorf("OpenWallet with empty password: %v", err)
	}
	// RenameAccount: empty name removes the name (documented).
	if err := voidClient.RenameAccount(ctx, 0, ""); err != nil {
		t.Errorf("RenameAccount with empty name: %v", err)
	}
	// SweepSpendable: All=true sweeps without FromAddresses.
	if _, err := sendClient.SweepSpendable(ctx, wallet.SweepParams{
		DestinationAddress: "tmltool1dest",
		All:                true,
	}); err != nil {
		t.Errorf("SweepSpendable with All and no FromAddresses: %v", err)
	}
	// ListTransactionsByAddress: nil address lists across all addresses.
	if _, err := listClient.ListTransactionsByAddress(ctx, 0, nil, 20); err != nil {
		t.Errorf("ListTransactionsByAddress with nil address: %v", err)
	}
	// ConcludeOrder: nil OutputAddress derives a fresh receive address.
	if _, err := sendClient.ConcludeOrder(ctx, wallet.ConcludeOrderParams{OrderID: "ord1"}); err != nil {
		t.Errorf("ConcludeOrder with nil OutputAddress: %v", err)
	}
	// FillOrder: nil OutputAddress derives a fresh receive address.
	if _, err := sendClient.FillOrder(ctx, wallet.FillOrderParams{
		OrderID:    "ord1",
		FillAmount: wallet.Amount{Atoms: "1"},
	}); err != nil {
		t.Errorf("FillOrder with nil OutputAddress: %v", err)
	}
	// CreateWallet: caller-supplied mnemonic may be absent from the reply.
	supplied := "word1 word2 word3 word4 word5 word6 word7 word8 word9 word10 word11 word12"
	if _, err := createClient.CreateWallet(ctx, wallet.CreateWalletParams{
		Path:     "/tmp/w.db",
		Mnemonic: &supplied,
	}); err != nil {
		t.Errorf("CreateWallet with supplied mnemonic: %v", err)
	}
}
