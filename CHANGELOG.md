# Changelog

All notable changes to the Mintlayer Go SDK are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
This project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [Unreleased]

### Changed

#### HTTP clients (`node`, `wallet`, `indexer`)

- Response size caps: every reply read is bounded (`WithMaxResponseBytes`,
  defaults 64 MiB for node/indexer and 16 MiB for wallet); oversized replies
  fail with `ErrResponseTooLarge` (node/wallet/indexer sentinels) instead of
  risking memory exhaustion. Error bodies retained in `indexer.HTTPError.Body`
  are additionally capped at 4 KiB.
- Deadline floor: requests whose context carries no deadline are bounded by
  `DefaultRequestTimeout` (60 s; `WithRequestTimeout` to override or disable)
  in all three clients — a hung server can no longer stall a call forever when
  `WithHTTPClient` removed the built-in timeout.
- Indexer: new `ErrTrailingData` sentinel — replies carrying bytes after the
  decoded JSON value now fail (previously silently accepted within the size
  budget); replies whose length exactly equals the size cap are correctly
  accepted (boundary probed).
- wasm: `New()` validates the wazero internals the externref shim relies on,
  failing at construction with a clear message if a future wazero upgrade
  changes their shape.
- Wallet client: HTTP 4xx/5xx statuses now fail the call before decoding
  (previously a proxy/gateway error page or a hostile 500 with a cached body
  could be decoded as daemon truth).

#### Numeric seam and protocol hygiene (`indexer`, `node`, `wallet`, `wasm`)

- `PerThousand` rejects non-finite encodings (NaN, infinities, hexadecimal
  float literals) that Go's `ParseFloat` accepts but no per-thousand ratio
  legitimately uses.
- All id-bearing indexer paths are URL-escaped (previously only the order-book
  pair and token-holders paths were), so separator injection (`/`, `?`, `#`) cannot redirect a
  request to a different endpoint. Dot-only segments in caller-supplied ids
  (`.` / `..`) remain caller-input validation territory.
- `TokensInfo` enforces the daemon contract (one entry per requested id);
  `HTTPError.Error()` truncates very long bodies and `RPCError.Error()`
  truncates very long daemon messages (log-forging bound; the retained fields
  are unchanged and already size-capped).
- Removed a leftover debug print from the wasm host; the RNG fill now fails
  loudly on partial writes instead of leaving a zero-filled buffer.

### Fixed

#### wasm package (`github.com/mintlayer/go-sdk/wasm`)

- Witness/signing calls with the zero-value `TxAdditionalInfo` failed: nil maps
  marshalled as JSON `null`, which the guest rejects. The zero value now encodes
  correctly as empty maps.



#### wasm package (`github.com/mintlayer/go-sdk/wasm`) and dependencies

- Upgraded `github.com/tetratelabs/wazero` from v1.8.0 to v1.12.0: decoding a signed
  transaction with v1.8.0 crashed the embedding process with an unrecoverable runtime fault
  (reentrant host callbacks inside the guest engine); fixed upstream since v1.9.0 and
  verified on v1.12.0. The module's minimum Go version is now 1.25 (was 1.21).
- The wasm client now serializes all guest-runtime access and decoded JSON documents are
  returned as copies instead of aliases into guest memory. Concurrency limitation: methods
  taking array parameters (`EncodeSignedTransactionIntent`, `EstimateTransactionSize`,
  `VerifyTransactionIntent`) fail cleanly with a guest table-access error when interleaved
  with other calls on one Client, on all current wazero releases; use them without
  interleaving or on a dedicated Client.

#### Node and wallet clients (`github.com/mintlayer/go-sdk/node`, `github.com/mintlayer/go-sdk/wallet`)

Strict JSON-RPC 2.0 response validation. Replies that previously decoded as silent success
with zero-value data now fail with sentinel errors (test with `errors.Is`):

- `ErrNoResult`: the success reply carries no `result` member. Void methods still require
  the member; `{"result": null}` remains the compliant reply for a method that returns
  nothing.
- `ErrNullResult`: explicit `null` result on a typed call, which would silently decode into
  zero values. Twelve documented node nullable lookups (`BlockIDAtHeight`,
  `BlockHeightInMainChain`, `GetBlock`, `GetBlockJSON`, `GetUTXO`, `StakePoolBalance`,
  `StakerBalance`, `PoolDecommissionDestination`, `DelegationShare`, `TokenInfo`,
  `OrderInfo`, mempool `GetTransaction`) still decode `null` into a Go pointer as
  "not found".
- `ErrProtocolViolation`: response `id` mismatch, `jsonrpc` version other than `"2.0"`,
  structurally invalid envelope (string or out-of-range id, top-level array), or trailing
  data after the response. Replies whose `id` cannot be tied to the request, including
  `null`-id replies, are always rejected.

#### Wallet client (`github.com/mintlayer/go-sdk/wallet`)

- Replies missing required data (for example a `null` balance in `staking_pool_balance`)
  now fail with `ErrMissingData` instead of returning a partially empty result object.
- Required identifier arguments (transaction, delegation, pool, and order ids, addresses,
  token ids, public key hex, hex payloads, and fill amounts) are validated client-side;
  empty or whitespace-only values fail before any request is sent.

### Added

- `node` and `wallet`: sentinel errors `ErrNoResult`, `ErrNullResult`, `ErrProtocolViolation`;
  `wallet.ErrMissingData`; strict-envelope, reply-validation, and argument-guard regression suites.

#### Indexer client (`github.com/mintlayer/go-sdk/indexer`)

Cursor pagination for the api-server v2 endpoints introduced in mintlayer-core PR #2130 (api-server 1.4.1):

- **Pools**: `ListPoolsPage` and `PoolsPager` — cursor envelope over `/v2/pool`; cursors work only with the default `by_height` sort. On `ListPoolsPage` any other sort with a cursor is a server 400 `Bad request`, propagated as `*HTTPError` (api-server contract); `PoolsPager` rejects the same combination client-side with a `*RequestError`.
- **Transactions**: `ListTransactionsPage` and `TransactionsPager` — cursor envelope over the global listing (newest block first, transactions in block order within each block); `WithOffsetMode("legacy"|"absolute")` selects the offset-based listing instead, and cursor + `offset_mode` is rejected client-side with a `*RequestError`. `Transaction.BlockID` is documented as the confirming block's hash (empty for mempool transactions).
- **Holders**: `ListCoinHolders`, `ListTokenHolders`, `CoinHoldersPager`, `TokenHoldersPager`, and the `Holder` type (address + amount; token ids are exact case-sensitive bech32, unknown ids are 404 `Token not found`).
- **Order book**: `GetOrderBook`, `OrderBookPager`, and the `OrderBookPage`/`OrderBookLevel`/`OrderBookPrice` types — aggregated price levels (exact reduced-rational price plus floored decimal rendering) per side; required `WithSide`, side-specific cursors, and the truncation invariant (`Truncated` true ⇒ `NextCursor` nil at the server's `OrderBookMaxOrders` = 10000-order cap; the paginator stops there).
- **Shared paginator**: generic `Pager[T]` (`NewPager`, `NextPage`, `Walk`, `NextCursor`, `Truncated`) and the `CursorPage[T]` `{items, next_cursor}` envelope; pre-1.4.1 bare-array responses are accepted and wrapped, a server-issued empty cursor is treated as end-of-listing, an empty fetched page ends the walk (the api-server issues a cursor only alongside items), and `NextPage` never loses the unserved remainder of a partially consumed page.
- **List options**: `WithItems` (validated 1..=100 = `MaxNumItems`; the server rejects `items=0` on every paginated endpoint), `WithOffset`, `WithCursor` (opaque, non-empty; never constructed client-side), `WithSort`, `WithOffsetMode`, `WithSide`; inapplicable options fail client-side with `*RequestError` — the single-page methods at call time, the cursor pagers at construction time (`PoolsPager` rejects non-default sorts, `TransactionsPager` rejects `WithOffsetMode`).
- **Typed errors**: `HTTPError.Message`/`HTTPError.Kind` populated from the server's `{"error": ...}` body, `ErrorKind` classification, and an `errors.Is` sentinel for every well-known server error (`ErrInvalidCursor`, `ErrInvalidNumItems`, `ErrTokenNotFound`, `ErrBadRequest`, `ErrInvalidOffsetMode`, `ErrInvalidPoolsSortOrder`, `ErrInvalidTokenID`, `ErrInvalidOrderPair`).

Documented semantics: page stability is only guaranteed once the indexer's scanner is fully caught up (walks during catch-up/reorgs may skip or repeat entries); offset-based listings remain unchanged as the simple alternative for shallow listings; on pools/holders/order book a cursor silently overrides the offset page position server-side.

Docs and examples: README indexer section, `docs/indexer.md` (cursor pagination guide, holders/order book reference, error table), and the runnable `examples/indexer-paging`.

---

## [0.1.0] — 2026-04-16

Initial public release of `github.com/mintlayer/go-sdk`.

### Added

#### Top-level client (`github.com/mintlayer/go-sdk`)
- `Config` struct with `NodeURL`, `IndexerURL`, `WalletURL`, `Username`, `Password`.
- `New(cfg Config) *Client` — constructs only the sub-clients whose URL is non-empty.
- `InitWASM(ctx) error` — opt-in WASM initialisation (~400 ms).
- `Close() error` — releases WASM resources.
- Convenience type re-exports: `Amount`, `Network`, `Mainnet`/`Testnet`/`Regtest`/`Signet`, `NewAmount`, `NewAmountZero`, `SignatureHashType`, `SourceId`, `TotalSupply`, `FreezableToken`, `TokenUnfreezable`, `TxAdditionalInfo`, `PoolInfo`, `OrderInfo`.

#### Node client (`github.com/mintlayer/go-sdk/node`)
- JSON-RPC 2.0 transport with `WithBasicAuth`, `WithHTTPClient`, `WithTimeout` options.
- **chainstate**: `ChainstateInfo`, `BestBlockID`, `BestBlockHeight`, `BlockIDAtHeight`, `BlockHeightInMainChain`, `GetBlock`, `GetBlockJSON`, `GetMainchainBlocks`, `GetUTXO`, `StakePoolBalance`, `StakerBalance`, `PoolDecommissionDestination`, `DelegationShare`, `TokenInfo`, `TokensInfo`, `OrderInfo`, `OrdersInfoByCurrencies`, `SubmitBlock`.
- **mempool**: `ContainsTx`, `ContainsOrphanTx`, `GetTransaction`, `SubmitTransaction`, `GetFeeRate`, `GetFeeRatePoints`, `MemoryUsage`.
- **node**: `NodeVersion`, `NodeShutdown`.
- **p2p**: `GetPeerCount`, `GetConnectedPeers`, `GetBindAddresses`, `AddReservedNode`, `RemoveReservedNode`, `Connect`, `Disconnect`, `ListBanned`, `Ban`, `Unban`.
- `RPCError` type with `Code` and `Message`.
- Unit tests using `httptest.NewServer` covering all RPC methods and error paths.

#### Indexer client (`github.com/mintlayer/go-sdk/indexer`)
- HTTP REST transport with `WithHTTPClient`, `WithTimeout` options.
- **chain**: `GetTip`, `GetGenesis`, `GetBlockIDAtHeight`.
- **block**: `GetBlock`, `GetBlockHeader`, `GetBlockReward`, `GetBlockTransactionIDs`.
- **transaction**: `ListTransactions`, `GetTransaction`, `GetTransactionMerklePath`, `GetTransactionOutput`, `SubmitTransaction`.
- **address**: `GetAddressInfo`, `GetSpendableUTXOs`, `GetAllUTXOs`, `GetDelegations`, `GetTokenAuthority`.
- **pool**: `ListPools`, `GetPool`, `GetPoolBlockStats`, `GetPoolDelegations`.
- **token/NFT**: `ListTokens`, `GetToken`, `GetTokenTransactions`, `FindTokensByTicker`, `GetNFT`.
- **order**: `ListOrders`, `GetOrder`, `ListOrdersByPair`.
- **statistics**: `GetCoinStatistics`, `GetTokenStatistics`, `GetFeeRate`.
- `PageOpts` and `PoolListOpts` pagination helpers.
- `HTTPError` type with `StatusCode` and `Body`.
- Unit tests using `httptest.NewServer`.

#### Wallet client (`github.com/mintlayer/go-sdk/wallet`)
- JSON-RPC 2.0 transport with `WithBasicAuth`, `WithHTTPClient`, `WithTimeout` options.
- **management**: `CreateWallet`, `RecoverWallet`, `OpenWallet`, `CloseWallet`, `GetWalletInfo`, `SyncWallet`, `RescanWallet`, `BestBlock`, `CreateAccount`, `RenameAccount`, `GetBalance`, `NewAddress`, `ShowReceiveAddresses`, `RevealPublicKey`, `EncryptPrivateKeys`, `UnlockPrivateKeys`, `LockPrivateKeys`.
- **transactions**: `AddressSend`, `TokenSend`, `SweepSpendable`, `SpendUTXO`, `ComposeTransaction`, `SignRawTransaction`, `InspectTransaction`, `SubmitTransaction`, `ListTransactionsByAddress`, `ListPendingTransactions`, `GetTransaction`, `AbandonTransaction`, `DepositData`.
- **staking**: `CreateStakePool`, `DecommissionStakePool`, `ListOwnedPools`, `GetPoolBalance`, `StartStaking`, `StopStaking`, `GetStakingStatus`, `CreateDelegation`, `DelegateStaking`, `WithdrawFromDelegation`, `ListDelegations`.
- **tokens**: `IssueToken`, `IssueNFT`, `MintTokens`, `UnmintTokens`, `LockTokenSupply`, `FreezeToken`, `UnfreezeToken`, `ChangeTokenAuthority`, `SendToken`.
- `RPCError` type with `Code` and `Message`.
- Unit tests using `httptest.NewServer`.

#### WASM client (`github.com/mintlayer/go-sdk/wasm`)
- Embedded `wasm_wrappers_bg.wasm` — no CGO, pure Go.
- **keys**: `MakePrivateKey`, `MakeDefaultAccountPrivkey`, `PublicKeyFromPrivateKey`, `ExtendedPublicKeyFromExtendedPrivateKey`, `MakeReceivingAddress`, `MakeChangeAddress`, `MakeReceivingAddressPublicKey`, `MakeChangeAddressPublicKey`.
- **addresses**: `EncodeDestination`, `PubkeyToPubkeyHashAddress`, `EncodeMultisigChallenge`, `MultisigChallengeToAddress`.
- **inputs**: `EncodeInputForUtxo`, `EncodeInputForWithdrawFromDelegation`, `EncodeInputForMintTokens`, `EncodeInputForUnmintTokens`, `EncodeInputForLockTokenSupply`, `EncodeInputForFreezeToken`, `EncodeInputForUnfreezeToken`, `EncodeInputForChangeTokenAuthority`, `EncodeInputForChangeTokenMetadataURI`, `EncodeInputForConcludeOrder`, `EncodeInputForFillOrder`, `EncodeInputForFreezeOrder`.
- **outputs**: `EncodeOutputTransfer`, `EncodeOutputTokenTransfer`, `EncodeOutputLockThenTransfer`, `EncodeOutputTokenLockThenTransfer`, `EncodeOutputCoinBurn`, `EncodeOutputTokenBurn`, `EncodeOutputCreateDelegation`, `EncodeOutputDelegateStaking`, `EncodeOutputCreateStakePool`, `EncodeOutputProduceBlockFromStake`, `EncodeOutputDataDeposit`, `EncodeOutputHTLC`, `EncodeOutputIssueFungibleToken`, `EncodeOutputIssueNFT`, `EncodeCreateOrderOutput`.
- **transactions**: `EncodeTransaction`, `EncodeOutpointSourceId`, `GetTransactionID`, `EstimateTransactionSize`, `EncodeSignedTransaction`, `EncodePartiallySignedTransaction`, `DecodePartiallySignedTransactionToJS`, `DecodeSignedTransactionToJS`, `ExtractHTLCSecret`, `InternalVerifyWitness`.
- **signing**: `EncodeWitness`, `EncodeWitnessNoSignature`, `EncodeWitnessHTLCSpend`, `EncodeWitnessHTLCRefundSingleSig`, `EncodeWitnessHTLCRefundMultisig`, `SignChallenge`, `VerifyChallenge`, `SignMessageForSpending`, `VerifySignatureForSpending`.
- **timelocks**: `EncodeLockForBlockCount`, `EncodeLockForSeconds`, `EncodeLockUntilHeight`, `EncodeLockUntilTime`.
- **staking**: `EncodeStakePoolData`, `EffectivePoolBalance`, `StakingPoolSpendMaturityBlockCount`.
- **fees**: `FungibleTokenIssuanceFee`, `NftIssuanceFee`, `DataDepositFee`, `TokenSupplyChangeFee`, `TokenFreezeFee`, `TokenChangeAuthorityFee`.
- **IDs**: `GetPoolId`, `GetTokenId`, `GetDelegationId`, `GetOrderId`.
- **intent**: `MakeTransactionIntentMessageToSign`, `EncodeSignedTransactionIntent`, `VerifyTransactionIntent`.
- `Amount` value type with `NewAmount`, `NewAmountZero`, `Atoms()`, JSON marshal/unmarshal.
- `Network`, `SignatureHashType`, `SourceId`, `TotalSupply`, `FreezableToken`, `TokenUnfreezable` enum types with documented constants.

#### Examples
- `examples/send-coins/` — full manual send flow: key derivation → UTXO fetch → build → sign → submit.
- `examples/issue-token/` — issue a fungible token and mint initial supply via the wallet daemon.

#### CI
- GitHub Actions workflow (`.github/workflows/ci.yml`):
  - `build` job: `go build ./...` and `go vet` on Go 1.25.
  - Separate `test-node`, `test-indexer`, `test-wallet`, `test-wasm` jobs for fast per-package feedback.
  - `all-tests` gate job that requires all test jobs to pass.

[Unreleased]: https://github.com/mintlayer/go-sdk/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/mintlayer/go-sdk/releases/tag/v0.1.0
