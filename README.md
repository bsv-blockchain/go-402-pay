<div align="center">

# 💸&nbsp;&nbsp;go-402-pay

**BRC-121 Simple 402 Payments for Go: paywall middleware and a paying HTTP client for BSV micropayments.**

<br/>

<a href="https://github.com/bsv-blockchain/go-402-pay/releases"><img src="https://img.shields.io/github/release-pre/bsv-blockchain/go-402-pay?include_prereleases&style=flat-square&logo=github&color=black" alt="Release"></a>
<a href="https://golang.org/"><img src="https://img.shields.io/github/go-mod/go-version/bsv-blockchain/go-402-pay?style=flat-square&logo=go&color=00ADD8" alt="Go Version"></a>
<a href="https://github.com/bsv-blockchain/go-402-pay/blob/master/LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="License"></a>

<br/>

<table align="center" border="0">
  <tr>
    <td align="right">
       <code>CI / CD</code> &nbsp;&nbsp;
    </td>
    <td align="left">
       <a href="https://github.com/bsv-blockchain/go-402-pay/actions"><img src="https://img.shields.io/github/actions/workflow/status/bsv-blockchain/go-402-pay/fortress.yml?branch=master&label=build&logo=github&style=flat-square" alt="Build"></a>
       <a href="https://github.com/bsv-blockchain/go-402-pay/actions"><img src="https://img.shields.io/github/last-commit/bsv-blockchain/go-402-pay?style=flat-square&logo=git&logoColor=white&label=last%20update" alt="Last Commit"></a>
    </td>
    <td align="right">
       &nbsp;&nbsp;&nbsp;&nbsp; <code>Quality</code> &nbsp;&nbsp;
    </td>
    <td align="left">
       <a href="https://codecov.io/gh/bsv-blockchain/go-402-pay"><img src="https://codecov.io/gh/bsv-blockchain/go-402-pay/branch/master/graph/badge.svg?style=flat-square" alt="Coverage"></a>
    </td>
  </tr>

  <tr>
    <td align="right">
       <code>Security</code> &nbsp;&nbsp;
    </td>
    <td align="left">
       <a href="https://scorecard.dev/viewer/?uri=github.com/bsv-blockchain/go-402-pay"><img src="https://api.scorecard.dev/projects/github.com/bsv-blockchain/go-402-pay/badge?style=flat-square" alt="Scorecard"></a>
       <a href=".github/SECURITY.md"><img src="https://img.shields.io/badge/policy-active-success?style=flat-square&logo=security&logoColor=white" alt="Security"></a>
    </td>
    <td align="right">
       &nbsp;&nbsp;&nbsp;&nbsp; <code>Community</code> &nbsp;&nbsp;
    </td>
    <td align="left">
       <a href="https://github.com/bsv-blockchain/go-402-pay/graphs/contributors"><img src="https://img.shields.io/github/contributors/bsv-blockchain/go-402-pay?style=flat-square&color=orange" alt="Contributors"></a>
       <a href="https://deepwiki.com/bsv-blockchain/go-402-pay"><img src="https://deepwiki.com/badge.svg" alt="Ask DeepWiki"></a>
    </td>
  </tr>
</table>

</div>

<br/>
<br/>

<div align="center">

### <code>Project Navigation</code>

</div>

<table align="center">
  <tr>
    <td align="center" width="33%">
       📦&nbsp;<a href="#-installation"><code>Installation</code></a>
    </td>
    <td align="center" width="33%">
       🧪&nbsp;<a href="#-examples--tests"><code>Examples&nbsp;&&nbsp;Tests</code></a>
    </td>
    <td align="center" width="33%">
       📚&nbsp;<a href="#-documentation"><code>Documentation</code></a>
    </td>
  </tr>
  <tr>
    <td align="center">
       🤝&nbsp;<a href="#-contributing"><code>Contributing</code></a>
    </td>
    <td align="center">
       🛠️&nbsp;<a href="#-code-standards"><code>Code&nbsp;Standards</code></a>
    </td>
    <td align="center">
       ⚡&nbsp;<a href="#-benchmarks"><code>Benchmarks</code></a>
    </td>
  </tr>
  <tr>
    <td align="center">
       🤖&nbsp;<a href="#-ai-usage--assistant-guidelines"><code>AI&nbsp;Usage</code></a>
    </td>
    <td align="center">
       ⚖️&nbsp;<a href="#-license"><code>License</code></a>
    </td>
    <td align="center">
       👥&nbsp;<a href="#-maintainers"><code>Maintainers</code></a>
    </td>
  </tr>
</table>
<br/>

## 📖 Overview

**go-402-pay** is the Go implementation of [BRC-121 Simple 402 Payments](https://brc.dev/121) and the Go port of [`@bsv/402-pay`](https://github.com/bsv-blockchain/402-pay). It lets an HTTP server charge satoshis per request and lets a client pay automatically, with no accounts, API keys or payment processor in between.

A server answers a priced request with `402 Payment Required`, the price and its identity key. The client builds a [BRC-29](https://brc.dev/29) payment transaction with its wallet, attaches it as `x-bsv-*` headers and retries. The server internalizes the payment through its own wallet and serves the content. Replays are rejected because the server wallet refuses a transaction it has already accepted.

```mermaid
sequenceDiagram
    participant C as Client (pay402.Client)
    participant CW as Client wallet
    participant S as Server (pay402.Paywall)
    participant SW as Server wallet
    C->>S: GET /article
    S-->>C: 402 Payment Required<br/>x-bsv-sats: 100, x-bsv-server: identity key
    C->>CW: derive BRC-29 key, createAction (100 sats, P2PKH)
    CW-->>C: BEEF transaction
    C->>S: GET /article + x-bsv-beef, sender, nonce, time, vout
    S->>S: check headers, timestamp window, output value
    S->>SW: internalizeAction (BEEF + BRC-29 remittance)
    SW-->>S: accepted (or declined on replay)
    S-->>C: 200 OK + content
```

### Core Capabilities
- **One core, every framework**: `pay402.Paywall` prices, validates and internalizes payments once; the `net/http`, Gin, Echo and Fiber adapters only translate requests and responses
- **Paying client**: `pay402.Client` answers 402 challenges, replays request bodies on the paid retry and caches paid `GET` responses
- **Safe by default**: concurrency-safe identity-key caching, free routes that never touch the wallet, fail-closed decisions, sentinel errors for every rejection reason
- **Wire compatible**: the same headers, key derivation and custom instructions as the TypeScript package and the [`402-extension`](https://github.com/bsv-blockchain/402-extension) browser extension

### Packages

| Package       | Import path                                  | Framework                              |
|---------------|----------------------------------------------|----------------------------------------|
| `pay402`      | `github.com/bsv-blockchain/go-402-pay`       | `net/http` (core, client, protocol)    |
| `pay402gin`   | `github.com/bsv-blockchain/go-402-pay/gin`   | [Gin](https://gin-gonic.com) v1        |
| `pay402echo`  | `github.com/bsv-blockchain/go-402-pay/echo`  | [Echo](https://echo.labstack.com) v5   |
| `pay402fiber` | `github.com/bsv-blockchain/go-402-pay/fiber` | [Fiber](https://gofiber.io) v3         |

Each adapter is its own Go module, so the core never pulls in a web framework you don't use.

<br/>

## 📦 Installation

**go-402-pay** requires a [supported release of Go](https://golang.org/doc/devel/release.html#policy) (1.26 or newer).
```shell script
go get -u github.com/bsv-blockchain/go-402-pay
```

Add the adapter for your framework, if any:
```shell script
go get -u github.com/bsv-blockchain/go-402-pay/gin    # Gin
go get -u github.com/bsv-blockchain/go-402-pay/echo   # Echo v5
go get -u github.com/bsv-blockchain/go-402-pay/fiber  # Fiber v3
```

You also need a [BRC-100](https://brc.dev/100) `wallet.Interface` from the [go-sdk](https://github.com/bsv-blockchain/go-sdk): the server's wallet receives payments and the client's wallet funds them.

<br/>

## 📚 Documentation

- **API Reference** – Dive into the godocs at [pkg.go.dev/github.com/bsv-blockchain/go-402-pay](https://pkg.go.dev/github.com/bsv-blockchain/go-402-pay) (and the [gin](https://pkg.go.dev/github.com/bsv-blockchain/go-402-pay/gin), [echo](https://pkg.go.dev/github.com/bsv-blockchain/go-402-pay/echo) and [fiber](https://pkg.go.dev/github.com/bsv-blockchain/go-402-pay/fiber) adapters)
- **Usage Examples** – Run the [server and client programs](examples) or browse the [example functions](example_test.go)
- **Benchmarks** – Check the latest numbers in the [benchmark results](#benchmark-results)
- **Test Suite** – Review the [unit tests](paywall_test.go), [protocol tests](protocol_test.go) and [fuzz tests](validate_fuzz_test.go) (powered by [`testify`](https://github.com/stretchr/testify))

### Server: `net/http`

```go
import pay402 "github.com/bsv-blockchain/go-402-pay"

pw, err := pay402.NewPaywall(pay402.Options{
    Wallet: serverWallet, // a BRC-100 wallet.Interface
    CalculatePrice: func(path string) uint64 {
        if path == "/article" {
            return 100 // satoshis
        }
        return 0 // free
    },
})
if err != nil {
    log.Fatal(err)
}

mux := http.NewServeMux()
mux.HandleFunc("/article", func(w http.ResponseWriter, r *http.Request) {
    payment, ok := pay402.PaymentFromContext(r.Context())
    if ok {
        fmt.Fprintf(w, "paid %d sats in %s\n", payment.SatoshisPaid, payment.TXID)
    }
})

srv := &http.Server{Addr: ":8080", Handler: pw.Middleware(mux), ReadHeaderTimeout: 10 * time.Second}
log.Fatal(srv.ListenAndServe())
```

`Paywall.Middleware` has the standard `func(http.Handler) http.Handler` shape, so it chains with any `net/http` router.

### Server: Gin, Echo and Fiber

Every adapter takes the same `*pay402.Paywall` and exposes `Middleware` plus a framework-shaped `PaymentFromContext`.

```go
// Gin
r := gin.New()
r.Use(pay402gin.Middleware(pw))
r.GET("/article", func(c *gin.Context) {
    payment, _ := pay402gin.PaymentFromContext(c)
    c.String(http.StatusOK, "paid in %s", payment.TXID)
})

// Echo v5
e := echo.New()
e.Use(pay402echo.Middleware(pw))
e.GET("/article", func(c *echo.Context) error {
    payment, _ := pay402echo.PaymentFromContext(c)
    return c.String(http.StatusOK, "paid in "+payment.TXID)
})

// Fiber v3
app := fiber.New()
app.Use(pay402fiber.Middleware(pw))
app.Get("/article", func(c fiber.Ctx) error {
    payment, _ := pay402fiber.PaymentFromContext(c)
    return c.SendString("paid in " + payment.TXID)
})
```

The payment also travels in the request context (`c.Request.Context()`, `c.Request().Context()`, `c.Context()`), so `pay402.PaymentFromContext` works in any code that receives a `context.Context`.

For other frameworks, call `Paywall.Evaluate` directly and act on the returned `Decision` (`OutcomeFree`, `OutcomePaid`, `OutcomePaymentRequired`, `OutcomeError`); the adapters are about 40 lines each and make good templates.

### Server: chi and other `net/http` routers

`Paywall.Middleware` is a plain `func(http.Handler) http.Handler`, the middleware type that [chi](https://go-chi.io), gorilla/mux and most `net/http` routers accept, so they need no adapter:

```go
r := chi.NewRouter()
r.Use(pw.Middleware)
r.Get("/article", func(w http.ResponseWriter, r *http.Request) {
    payment, _ := pay402.PaymentFromContext(r.Context())
    fmt.Fprintf(w, "paid in %s", payment.TXID)
})
```

Prices are looked up by `r.URL.Path`, so routes inside mounted sub-routers are priced by their full path.

### Browser clients and CORS

JavaScript that calls a paid API from another origin needs a CORS policy that lets it send the payment and read the challenge:

- allow the payment request headers, `pay402.PaymentHeaderNames()`
- expose the challenge response headers, `pay402.ChallengeHeaderNames()`
- wrap the paywall in the CORS middleware, not the other way around: a preflight `OPTIONS` request never carries a payment, so a paywall in front of CORS answers it with 402 and the browser blocks the paid retry

For example, with [rs/cors](https://github.com/rs/cors):

```go
c := cors.New(cors.Options{
    AllowedOrigins: []string{"https://app.example"},
    AllowedHeaders: pay402.PaymentHeaderNames(),
    ExposedHeaders: pay402.ChallengeHeaderNames(),
})
handler := c.Handler(pw.Middleware(mux))
```

The library sets no CORS headers itself, matching `@bsv/402-pay`, so your application's policy stays in charge.

### Client

```go
client, err := pay402.NewClient(pay402.ClientOptions{Wallet: clientWallet})
if err != nil {
    log.Fatal(err)
}

req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.com/article", nil)
res, err := client.Do(req)
```

On a 402 challenge the client builds the payment and resends the request, including its body. A successful paid `GET` is cached for 30 minutes by default (`CacheTimeout`; a negative value disables caching). To attach a payment to a request yourself, for example in a custom transport:

```go
headers, err := pay402.ConstructPaymentHeaders(ctx, clientWallet, url, sats, serverIdentityKey)
headers.Apply(req.Header)
```

### Protocol Headers

| Direction       | Header         | Value                                              |
|-----------------|----------------|----------------------------------------------------|
| Server → Client | `x-bsv-sats`   | Required amount in satoshis                        |
| Server → Client | `x-bsv-server` | Server identity public key (DER hex)               |
| Client → Server | `x-bsv-beef`   | Base64 BEEF payment transaction                    |
| Client → Server | `x-bsv-sender` | Client identity public key (DER hex)               |
| Client → Server | `x-bsv-nonce`  | Base64 derivation prefix (8 random bytes)          |
| Client → Server | `x-bsv-time`   | Unix timestamp in milliseconds (derivation suffix) |
| Client → Server | `x-bsv-vout`   | Index of the payment output                        |

The payment output is a P2PKH to the key both sides derive with BRC-42, protocol `[2, "3241645161d8"]` (`pay402.BRC29Protocol()`) and key ID `nonce + " " + base64(time)`.

### Configuration

| Option                       | Default              | Meaning                                                    |
|------------------------------|----------------------|------------------------------------------------------------|
| `Options.Wallet`             | required             | Server wallet that receives payments                       |
| `Options.CalculatePrice`     | required             | Price per path in satoshis; `0` makes the path free        |
| `Options.PaymentWindow`      | `30s`                | Allowed clock skew of `x-bsv-time`, in either direction    |
| `Options.Logger`             | `slog.Default()`     | Info on accept, Warn on reject, Error on wallet failure    |
| `ClientOptions.Wallet`       | required             | Client wallet that funds payments                          |
| `ClientOptions.HTTPClient`   | `http.DefaultClient` | Transport for both the first and the paid request          |
| `ClientOptions.CacheTimeout` | `30m`                | Lifetime of cached paid `GET` responses; negative disables |

### Errors

Rejections surface as `Decision.Err` (and from `ValidatePayment`) and wrap sentinel errors, so match them with `errors.Is`:

| Error                                                     | Cause                                                      |
|-----------------------------------------------------------|------------------------------------------------------------|
| `ErrMissingPaymentHeaders`                                | One or more `x-bsv-*` payment headers absent               |
| `ErrInvalidTimestamp`, `ErrPaymentExpired`                | `x-bsv-time` malformed or outside the payment window       |
| `ErrInvalidBEEF`, `ErrInvalidOutputIndex`                 | Transaction or output index unusable                       |
| `ErrInsufficientPayment`                                  | Payment output worth less than the price                   |
| `ErrInvalidSenderKey`, `ErrInvalidNonce`                  | Remittance fields malformed                                |
| `ErrPaymentNotAccepted`                                   | Server wallet declined the transaction (replay)            |
| `ErrInternalizeFailed`                                    | Server wallet returned an error while internalizing        |
| `ErrIdentityKeyUnavailable`                               | Server wallet could not supply its identity key (HTTP 500) |
| `ErrNilWallet`, `ErrNilPriceFunc`                         | Missing required option                                    |
| `ErrInvalidURL`, `ErrInvalidServerKey`, `ErrZeroAmount`   | Client could not build a payment                           |
| `ErrEmptyWalletResult`                                    | A wallet call returned neither a result nor an error       |

<details>
<summary><strong><code>Migrating from the pre-release API</code></strong></summary>
<br/>

The wire protocol is unchanged, but the Go API was redesigned before the first tagged release:

| Before                                                    | Now                                                                    |
|-----------------------------------------------------------|------------------------------------------------------------------------|
| `PaymentMiddleware(MiddlewareOptions{...}, next)`         | `pw, err := NewPaywall(Options{...})`, then `pw.Middleware(next)`      |
| `pay402gin.PaymentMiddleware(pay402gin.Options{...})`     | `pay402gin.Middleware(pw)` (the same for echo and fiber)               |
| `CalculatePrice func(path string) int`                    | `CalculatePrice func(path string) uint64`                              |
| `PaymentWindowMs int`, `DefaultPaymentWindowMs`           | `PaymentWindow time.Duration`, `DefaultPaymentWindow`                  |
| `PaymentFromContext(ctx) (*PaymentResult, int, bool)`     | `PaymentFromContext(ctx) (*PaymentResult, bool)`, price in `.Price`    |
| `ValidatePaymentFromHeaders(...)` returning `(nil, nil)`  | `ValidatePayment(ctx, w, h, path, price, window)` with sentinel errors |
| `NewClient402(Client402Options{...})`, `Do(ctx, req)`     | `NewClient(ClientOptions{...})`, `Do(req)` using `req.Context()`       |
| `ConstructPaymentHeaders(...) (map[string]string, error)` | `ConstructPaymentHeaders(...) (PaymentHeaders, error)`                 |
| `BRC29ProtocolID` variable                                | `BRC29Protocol()` function                                             |
| Fiber v2, Echo v4                                         | Fiber v3, Echo v5                                                      |

</details>

<details>
<summary><strong><code>Development Build Commands</code></strong></summary>
<br/>

Get the [MAGE-X](https://github.com/mrz1836/mage-x) build tool for development:
```shell script
go install github.com/mrz1836/mage-x/cmd/magex@latest
```

View all build commands

```bash script
magex help
```

Run `magex` from the repository root: it discovers all four Go modules (the root and the `echo`, `fiber` and `gin` adapters) and runs each command in every module.

</details>

<details>
<summary><strong><code>Repository Features</code></strong></summary>
<br/>

This repository includes 25+ built-in features covering CI/CD, security, code quality, developer experience, and community tooling.

**[View the full Repository Features list →](.github/docs/repository-features.md)**

</details>

<details>
<summary><strong><code>Library Deployment</code></strong></summary>
<br/>

This project uses [goreleaser](https://github.com/goreleaser/goreleaser) for streamlined binary and library deployment to GitHub. To get started, install it via:

```bash
brew install goreleaser
```

The release process is defined in the [.goreleaser.yml](.goreleaser.yml) configuration file.

Then create and push a new Git tag using:

```bash
magex version:bump push=true bump=patch branch=master
```

This process ensures consistent, repeatable releases with properly versioned artifacts and citation metadata.

**Adapter modules.** The `echo`, `fiber` and `gin` directories are separate Go modules, versioned with directory-prefixed tags. Each one `require`s a tagged root version (its `replace => ../` only applies inside this repository), so release in this order:

1. Tag the root module (`vX.Y.Z`) as above.
2. If the root API changed, update `require github.com/bsv-blockchain/go-402-pay vX.Y.Z` in each adapter's `go.mod` and merge that.
3. Tag each adapter on master:

```bash
git tag echo/vX.Y.Z && git tag fiber/vX.Y.Z && git tag gin/vX.Y.Z
git push origin echo/vX.Y.Z fiber/vX.Y.Z gin/vX.Y.Z
```

Only `v*` tags trigger the release workflow, so adapter tags publish through the Go module proxy without a GitHub release.

</details>

<details>
<summary><strong><code>Pre-commit Hooks</code></strong></summary>
<br/>

Set up the Go-Pre-commit System to run the same formatting, linting, and tests defined in [AGENTS.md](.github/AGENTS.md) before every commit:

```bash
go install github.com/mrz1836/go-pre-commit/cmd/go-pre-commit@latest
go-pre-commit install
```

The system is configured via modular env files in [.github/env/](.github/env/README.md) and provides 17x faster execution than traditional Python-based pre-commit hooks. See the [complete documentation](http://github.com/mrz1836/go-pre-commit) for details.

</details>

<details>
<summary><strong><code>GitHub Workflows</code></strong></summary>
<br/>

All workflows are driven by modular configuration in [`.github/env/`](.github/env/README.md) — no YAML editing required.

**[View all workflows and the control center →](.github/docs/workflows.md)**

</details>

<details>
<summary><strong><code>Updating Dependencies</code></strong></summary>
<br/>

To update all dependencies (Go modules, linters, and related tools), run:

```bash
magex deps:update
```

This command ensures all dependencies are brought up to date in a single step, including Go modules and any tools managed by [MAGE-X](https://github.com/mrz1836/mage-x). It is the recommended way to keep your development environment and CI in sync with the latest versions.

</details>

### Related Projects & Specifications

- [`@bsv/402-pay`](https://github.com/bsv-blockchain/402-pay) – TypeScript original (Express middleware and fetch wrapper)
- [`402-extension`](https://github.com/bsv-blockchain/402-extension) – Chrome extension that pays 402 challenges in the browser
- [BRC-121](https://brc.dev/121) – Simple 402 Payments
- [BRC-29](https://brc.dev/29) – Simple authenticated BSV P2PKH payment protocol (key derivation)
- [BRC-95](https://brc.dev/95) – Atomic BEEF transactions

<br/>

## 🧪 Examples & Tests

All unit tests and [examples](examples) run via [GitHub Actions](https://github.com/bsv-blockchain/go-402-pay/actions) and use [Go version 1.27.x](https://go.dev/doc/go1.27), with compatibility checks on 1.26.x. View the [configuration file](.github/workflows/fortress.yml).

Run all tests (fast):

```bash script
magex test
```

Run all tests with race detector (slower):
```bash script
magex test:race
```

Try the protocol end to end against a local [BRC-100](https://brc.dev/100) wallet that serves the HTTP wallet wire (go-sdk's default endpoint is `http://localhost:3301`):

```bash script
go run ./examples/server -wallet http://localhost:3301
go run ./examples/client -url http://localhost:8402/article -wallet http://localhost:3301
```

<br/>

## ⚡ Benchmarks

Run the Go [benchmarks](pay402_benchmark_test.go) in every module:

```bash script
magex bench
```

<br/>

### Benchmark Results

| Benchmark                                                  | Iterations    |   ns/op |  B/op | allocs/op |
|------------------------------------------------------------|--------------:|--------:|------:|----------:|
| [PaywallEvaluateFree](pay402_benchmark_test.go)            | 1,000,000,000 |    6.80 |     0 |         0 |
| [PaywallEvaluateChallenge](pay402_benchmark_test.go)       |   719,001,199 |   16.71 |     0 |         0 |
| [ValidatePayment](pay402_benchmark_test.go)                |       355,326 |  33,576 | 1,893 |        41 |
| [PaywallEvaluatePaid](pay402_benchmark_test.go)            |       358,272 |  33,651 | 1,949 |        44 |
| [PaywallMiddleware](pay402_benchmark_test.go) (paid)       |       326,542 |  36,865 | 9,197 |        83 |
| [ConstructPaymentHeaders](pay402_benchmark_test.go)        |        46,413 | 256,883 | 7,694 |       181 |
| [Gin MiddlewarePaid](gin/middleware_benchmark_test.go)     |       292,688 |  45,951 | 9,501 |        84 |
| [Echo MiddlewarePaid](echo/middleware_benchmark_test.go)   |       327,788 |  40,344 | 9,491 |        83 |
| [Fiber MiddlewarePaid](fiber/middleware_benchmark_test.go) |       350,347 |  34,430 | 2,153 |        47 |

> Free routes and challenges are allocation-free after the identity key is cached. Paid requests are dominated by BEEF parsing and public-key decoding; wallet calls are mocked, so production latency adds your wallet's `internalizeAction` round trip. `ConstructPaymentHeaders` includes real BRC-42 key derivation. The Gin and Echo numbers include `httptest` request and recorder allocations; Fiber is measured on a reused `fasthttp.RequestCtx`.
> Executed on an Apple M1 Max (ARM64) with Go 1.27.5.

<br/>

## 🛠️ Code Standards
Read more about this Go project's [code standards](.github/CODE_STANDARDS.md).

<br/>

## 🤖 AI Usage & Assistant Guidelines
Read the [AI Usage & Assistant Guidelines](.github/tech-conventions/ai-compliance.md) for details on how AI is used in this project and how to interact with the AI assistants.

<br/>

## 👥 Maintainers
| [<img src="https://github.com/sirdeggen.png" height="50" width="50" alt="Deggen" />](https://github.com/sirdeggen) | [<img src="https://github.com/mrz1836.png" height="50" width="50" alt="MrZ" />](https://github.com/mrz1836) |
|:------------------------------------------------------------------------------------------------------------------:|:-----------------------------------------------------------------------------------------------------------:|
|                                      [Deggen](https://github.com/sirdeggen)                                       |                                      [MrZ](https://github.com/mrz1836)                                      |

<br/>

## 🤝 Contributing
View the [contributing guidelines](.github/CONTRIBUTING.md) and please follow the [code of conduct](.github/CODE_OF_CONDUCT.md).

### How can I help?
All kinds of contributions are welcome :raised_hands:!
The most basic way to show your support is to star :star2: the project, or to raise issues :speech_balloon:.

[![Stars](https://img.shields.io/github/stars/bsv-blockchain/go-402-pay?label=Please%20like%20us&style=social&v=1)](https://github.com/bsv-blockchain/go-402-pay/stargazers)

<br/>

## 📝 License

[![License](https://img.shields.io/badge/license-Apache--2.0-blue?style=flat&logo=springsecurity&logoColor=white)](LICENSE)
