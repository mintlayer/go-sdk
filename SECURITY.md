# Security Policy

## Bug bounty scope

The [Mintlayer Bug Bounty Program](https://www.mintlayer.org/bug-bounty-program) currently covers **only [mintlayer-core](https://github.com/mintlayer/mintlayer-core) (latest stable release)**.

**This repository — the Mintlayer Go SDK — is not part of the Bug Bounty Program.** Security reports about this component are **not eligible for bug bounty rewards**.

## Non-critical and non-exploitable bugs

For bugs in this SDK that are not critical or exploitable — incorrect error handling, documentation errors, minor logic issues, usability problems — please open a direct [pull request](https://github.com/mintlayer/go-sdk/pulls) or [GitHub issue](https://github.com/mintlayer/go-sdk/issues) on this repository rather than sending a bug bounty report.

## Critical security issues in this component

If you find a genuinely critical, exploitable security issue affecting this component, email [security@mintlayer.org](mailto:security@mintlayer.org) (PGP key: [security.asc](https://www.mintlayer.org/assets/keys/security.asc)) with:

- A working Proof of Concept (PoC) reproduced locally
- The observed output demonstrating the issue

Note that even critical issues in this component are **out of scope for monetary bounty rewards**.

Purely theoretical reports, static-analysis-only findings, or unverified LLM reports without a working, reproducible PoC will be closed without triage or response.
