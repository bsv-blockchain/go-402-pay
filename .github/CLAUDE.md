# CLAUDE.md

## 📦 Project Summary

**go-402-pay** is the Go implementation of [BRC-121 Simple 402 Payments](https://brc.dev/121): HTTP server middleware and a paying client for BSV micropayments. A server answers a priced request with `402 Payment Required` plus the price and its identity key; the client builds a BRC-29 payment transaction with its wallet, attaches it as `x-bsv-*` headers, and retries; the server internalizes the payment through its own wallet and serves the content.

### Core Capabilities
- **Framework-agnostic core**: `pay402.Paywall` prices, validates and internalizes payments once; adapters only translate requests and responses
- **Server middleware**: `net/http` in the root package, plus Gin, Echo (v5) and Fiber (v3) adapters
- **Paying client**: `pay402.Client` answers 402 challenges automatically, replays request bodies and caches paid `GET` responses
- **Wire compatibility**: byte-compatible headers and key derivation with the TypeScript [`@bsv/402-pay`](https://github.com/bsv-blockchain/ts-402-pay) package

### Repository Layout & Releases
This repository holds **four Go modules**: the root module (`github.com/bsv-blockchain/go-402-pay`, package `pay402`) and three adapter modules in `echo/`, `fiber/` and `gin/`. Each adapter `require`s a tagged root version and carries `replace github.com/bsv-blockchain/go-402-pay => ../` for local development and CI only (Go ignores `replace` in dependencies).

* Run `magex` from the repository root: it discovers every `go.mod` and tests, lints and audits each module.
* Shared test helpers live in `internal/paytest` (importable by the adapter modules because they sit under the root import path).
* A release tags the root first (`vX.Y.Z`), then each adapter with its directory prefix (`echo/vX.Y.Z`, `fiber/vX.Y.Z`, `gin/vX.Y.Z`); when the root API changes, bump the adapters' `require` before tagging them.

## 🤖 Welcome, Claude

This repository uses **`AGENTS.md`** as the single source of truth for:

* Coding conventions (naming, formatting, commenting, testing)
* Contribution workflows (branch prefixes, commit message style, PR templates)
* Release, CI, and dependency‑management policies
* Security reporting and governance links

> **TL;DR:** **Read `AGENTS.md` first.**
> All technical or procedural questions are answered there.

### Quick Checklist for Claude

1. **Study `AGENTS.md`**
   Make sure every automated change or suggestion respects those rules.
2. **Follow branch‑prefix and commit‑message standards**
   They drive Mergify auto‑labeling and CI gates.
3. **Never tag releases**
4. **Pass CI**
   Run `go fmt`, `goimports`, `go vet`, `staticcheck`, and `golangci‑lint` locally before opening a PR.

If you encounter conflicting guidance elsewhere, `AGENTS.md` wins.
Questions or ambiguities? Open a discussion or ping a maintainer instead of guessing.

Happy hacking!
