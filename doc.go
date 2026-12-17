// Package pay402 implements BRC-121 Simple 402 Payments: HTTP server middleware
// and a paying client for BSV micropayments over HTTP.
//
// A server answers a priced request with 402 Payment Required, the price in
// satoshis (x-bsv-sats) and its identity key (x-bsv-server). The client builds a
// BRC-29 payment transaction with its wallet, attaches it as x-bsv-* request
// headers and retries. The server internalizes the payment through its own
// wallet and, once the wallet accepts it, serves the content.
//
// Key features include:
// - Paywall: a framework-agnostic core that prices, validates and internalizes payments
// - Paywall.Middleware: chainable net/http middleware built on the core
// - Client: an HTTP client that answers 402 challenges automatically
// - ConstructPaymentHeaders and ValidatePayment: the low-level protocol primitives
//
// Framework adapters for Gin, Echo and Fiber live in the gin, echo and fiber
// sub-modules of this repository; each one translates the framework's request
// and response types and delegates every decision to Paywall.Evaluate.
//
// Usage examples:
//
//	pw, err := pay402.NewPaywall(pay402.Options{
//	    Wallet:         serverWallet,
//	    CalculatePrice: func(path string) uint64 { return 100 },
//	})
//	if err != nil {
//	    return err
//	}
//	http.ListenAndServe(":8080", pw.Middleware(mux))
//
//	client, err := pay402.NewClient(pay402.ClientOptions{Wallet: clientWallet})
//	if err != nil {
//	    return err
//	}
//	res, err := client.Do(req)
//
// Important notes:
// - Paywall and Client are safe for concurrent use by multiple goroutines.
// - Replay protection comes from the server wallet: InternalizeAction must
// report Accepted=false for a transaction it has already processed.
// - The headers and key derivation are wire-compatible with the TypeScript
// @bsv/402-pay package.
//
// Specification: https://github.com/bitcoin-sv/BRCs/blob/master/payments/0121.md
package pay402
