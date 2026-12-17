package pay402

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet"
)

// PriceFunc returns the price of a request path in satoshis; 0 makes the path free.
type PriceFunc func(path string) uint64

// Options configures a Paywall.
type Options struct {
	// Wallet is the server wallet that receives payments. Required.
	Wallet wallet.Interface
	// CalculatePrice prices each request path. Required.
	CalculatePrice PriceFunc
	// PaymentWindow is the allowed clock skew for payment timestamps.
	// Zero or negative values use DefaultPaymentWindow.
	PaymentWindow time.Duration
	// Logger receives accept, reject and failure records. Defaults to slog.Default().
	Logger *slog.Logger
}

// Outcome classifies how a Paywall decided a request.
type Outcome int

// Outcome values. The zero value is OutcomeError, so an uninitialized Decision fails closed.
const (
	// OutcomeError means the paywall could not decide; respond 500 Internal Server Error.
	OutcomeError Outcome = iota
	// OutcomeFree means the path costs nothing; serve it.
	OutcomeFree
	// OutcomePaid means the wallet accepted a payment; serve it with Decision.Result in the context.
	OutcomePaid
	// OutcomePaymentRequired means no acceptable payment arrived; respond 402 with Send402.
	OutcomePaymentRequired
)

// String returns the outcome name for logs and test output.
func (o Outcome) String() string {
	switch o {
	case OutcomeError:
		return "error"
	case OutcomeFree:
		return "free"
	case OutcomePaid:
		return "paid"
	case OutcomePaymentRequired:
		return "payment-required"
	}

	return "Outcome(" + strconv.Itoa(int(o)) + ")"
}

// Decision is a Paywall's verdict on one request.
type Decision struct {
	// Outcome says how to respond.
	Outcome Outcome
	// Price is the path's price in satoshis; 0 for free paths.
	Price uint64
	// IdentityKey is the server identity key for the 402 response; set only for OutcomePaymentRequired.
	IdentityKey string
	// Result is the accepted payment; set only for OutcomePaid.
	Result *PaymentResult
	// Err explains OutcomeError, or why a payment was rejected for OutcomePaymentRequired
	// (ErrMissingPaymentHeaders when the request carried no payment).
	Err error
}

// Paywall decides whether requests are free, paid or require payment.
//
// It is the framework-agnostic core behind Middleware and the Gin, Echo and
// Fiber adapters. A Paywall is safe for concurrent use.
type Paywall struct {
	wallet wallet.Interface
	price  PriceFunc
	window time.Duration
	logger *slog.Logger
	now    func() time.Time

	// identityKey caches the server identity key after the first successful
	// fetch; mu serializes fetches so concurrent first requests share one call.
	identityKey atomic.Pointer[string]
	mu          sync.Mutex
}

// NewPaywall validates opts, applies defaults and returns a ready Paywall.
//
// Parameters:
// - opts: the wallet, price function and optional window and logger
//
// Returns:
// - *Paywall: the configured paywall
// - error: ErrNilWallet or ErrNilPriceFunc when a required option is missing
//
// Notes:
// - The server identity key is fetched lazily, on the first request that needs
// a 402 response, so constructing a Paywall makes no wallet calls.
func NewPaywall(opts Options) (*Paywall, error) {
	if opts.Wallet == nil {
		return nil, ErrNilWallet
	}

	if opts.CalculatePrice == nil {
		return nil, ErrNilPriceFunc
	}

	window := opts.PaymentWindow
	if window <= 0 {
		window = DefaultPaymentWindow
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &Paywall{
		wallet: opts.Wallet,
		price:  opts.CalculatePrice,
		window: window,
		logger: logger,
		now:    time.Now,
	}, nil
}

// IdentityKey returns the server identity key (DER hex) sent in 402 responses.
//
// Parameters:
// - ctx: controls cancellation of the wallet call on a cache miss
//
// Returns:
// - string: the identity key
// - error: wraps ErrIdentityKeyUnavailable when the wallet call fails
//
// Notes:
// - The first success is cached for the Paywall's lifetime; failures are not
// cached, so the next request retries.
// - Concurrent callers wait for a single in-flight wallet call.
func (p *Paywall) IdentityKey(ctx context.Context) (string, error) {
	if key := p.identityKey.Load(); key != nil {
		return *key, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if key := p.identityKey.Load(); key != nil {
		return *key, nil
	}

	res, err := p.wallet.GetPublicKey(ctx, wallet.GetPublicKeyArgs{IdentityKey: true}, "")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrIdentityKeyUnavailable, err)
	}

	if res == nil || res.PublicKey == nil {
		return "", fmt.Errorf("%w: %w", ErrIdentityKeyUnavailable, ErrEmptyWalletResult)
	}

	key := res.PublicKey.ToDERHex()
	p.identityKey.Store(&key)

	return key, nil
}

// Evaluate decides one request.
//
// This function performs the following steps:
// - Prices the path; a price of 0 returns OutcomeFree without touching the wallet
// - With no payment headers, returns OutcomePaymentRequired (Err is ErrMissingPaymentHeaders)
// - Otherwise validates and internalizes the payment with ValidatePayment
//   - Accepted: returns OutcomePaid with the PaymentResult
//   - Rejected: returns OutcomePaymentRequired with the rejection in Err
//
// - Returns OutcomeError when the identity key for a 402 response is unavailable
//
// Parameters:
// - ctx: the request context; controls cancellation of wallet calls
// - path: the request path passed to the price function
// - h: the request's payment headers
//
// Returns:
// - Decision: the outcome and the data needed to act on it
//
// Side Effects:
// - May internalize a payment into the server wallet.
// - Logs accepted payments at Info, rejected payments at Warn and wallet
// failures at Error; a request without payment headers is not logged.
func (p *Paywall) Evaluate(ctx context.Context, path string, h PaymentHeaders) Decision {
	price := p.price(path)
	if price == 0 {
		return Decision{Outcome: OutcomeFree}
	}

	if h == (PaymentHeaders{}) {
		return p.challenge(ctx, path, price, ErrMissingPaymentHeaders)
	}

	result, err := validatePayment(ctx, p.wallet, h, path, price, p.window, p.now())
	if err != nil {
		p.logger.WarnContext(ctx, "pay402: payment rejected", "path", path, "price", price, "error", err)

		return p.challenge(ctx, path, price, err)
	}

	p.logger.InfoContext(ctx, "pay402: payment accepted",
		"path", path,
		"price", price,
		"satoshis", result.SatoshisPaid,
		"txid", result.TXID,
		"sender", result.SenderIdentityKey,
	)

	return Decision{Outcome: OutcomePaid, Price: price, Result: result}
}

// Middleware wraps next with BRC-121 payment enforcement.
//
// Parameters:
// - next: the handler to call for free and paid requests
//
// Returns:
// - http.Handler: serves next for free paths, next with the payment in the
// request context (see PaymentFromContext) for paid requests, a 402 challenge
// when payment is required and 500 when the server identity key is unavailable
//
// Notes:
// - The signature matches the func(http.Handler) http.Handler middleware shape
// used by most net/http routers.
func (p *Paywall) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d := p.Evaluate(r.Context(), r.URL.Path, HeadersFromRequest(r))

		switch d.Outcome {
		case OutcomeFree:
			next.ServeHTTP(w, r)

			return
		case OutcomePaid:
			next.ServeHTTP(w, r.WithContext(NewContext(r.Context(), d.Result)))

			return
		case OutcomePaymentRequired:
			Send402(w, d.IdentityKey, d.Price)

			return
		case OutcomeError:
		}

		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	})
}

// challenge builds a 402 decision, or an error decision when the identity key is unavailable.
func (p *Paywall) challenge(ctx context.Context, path string, price uint64, reason error) Decision {
	key, err := p.IdentityKey(ctx)
	if err != nil {
		p.logger.ErrorContext(ctx, "pay402: cannot issue payment challenge", "path", path, "error", err)

		return Decision{Outcome: OutcomeError, Price: price, Err: err}
	}

	return Decision{Outcome: OutcomePaymentRequired, Price: price, IdentityKey: key, Err: reason}
}

// Send402 writes a BRC-121 402 Payment Required response.
//
// Parameters:
// - w: the response writer; nothing may have been written to it yet
// - serverIdentityKey: the server identity key (DER hex) for the x-bsv-server header
// - sats: the price in satoshis for the x-bsv-sats header
//
// Side Effects:
// - Sets the x-bsv-sats and x-bsv-server headers and writes the status line.
func Send402(w http.ResponseWriter, serverIdentityKey string, sats uint64) {
	w.Header().Set(HeaderSats, strconv.FormatUint(sats, 10))
	w.Header().Set(HeaderServer, serverIdentityKey)
	w.WriteHeader(http.StatusPaymentRequired)
}
