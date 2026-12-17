# go-402-pay examples

Two small programs that run the full [BRC-121](https://brc.dev/121) flow against real wallets:

| Program            | What it does                                                                     |
|--------------------|----------------------------------------------------------------------------------|
| [`server`](server) | `net/http` server: `/` is free, `/article` costs `-price` satoshis (default 100) |
| [`client`](client) | Fetches a URL with `pay402.Client`, paying the 402 challenge automatically       |

Both talk to a [BRC-100](https://brc.dev/100) wallet over go-sdk's HTTP wallet wire (`-wallet`, default `http://localhost:3301`). The server's wallet receives payments; the client's wallet funds them.

> [!WARNING]
> Payments are real BSV transactions on whatever network your wallets use. Keep keys in your wallet, never in code or this repository, and try small prices first.

## Run the server

```bash
go run ./examples/server -addr :8402 -wallet http://localhost:3301 -price 100
```

`http://localhost:8402/` answers 200. `http://localhost:8402/article` answers `402 Payment Required` with `x-bsv-sats` and `x-bsv-server` headers until a valid payment arrives.

## Pay with the Go client

```bash
go run ./examples/client -url http://localhost:8402/article -wallet http://localhost:3301
```

The client reads the challenge, builds the payment with its wallet, retries with the `x-bsv-*` headers and prints the paid response.

## Pay from a browser

A plain browser only shows the 402: it does not speak BRC-121. Install the [402 browser extension](https://github.com/bsv-blockchain/402-extension), connect it to a funded wallet and open `http://localhost:8402/article`; the extension answers the challenge and reloads the content.

For browser JavaScript on another origin, configure CORS as described in the [main README](../README.md#browser-clients-and-cors).

## Bring your own server wallet

The server only needs a `wallet.Interface` that can report its identity key and internalize payments. Instead of a wallet reached over HTTP you can embed one, for example from [go-wallet-toolbox](https://github.com/bsv-blockchain/go-wallet-toolbox), and pass it as `pay402.Options.Wallet`. Keep such wallets in their own module so the library itself stays dependency-light.
