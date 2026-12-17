package pay402

import (
	"context"
	"io"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet"
)

// This file exposes deterministic seams (clock, entropy) and small internals
// to the external pay402_test package. It is compiled only during tests.

// ValidatePaymentAt is ValidatePayment evaluated at a fixed time.
func ValidatePaymentAt(
	ctx context.Context,
	w wallet.Interface,
	h PaymentHeaders,
	path string,
	price uint64,
	window time.Duration,
	now time.Time,
) (*PaymentResult, error) {
	return validatePayment(ctx, w, h, path, price, window, now)
}

// ConstructPaymentHeadersWith is ConstructPaymentHeaders with a fixed clock and entropy source.
func ConstructPaymentHeadersWith(
	ctx context.Context,
	w wallet.Interface,
	rawURL string,
	sats uint64,
	serverIdentityKey string,
	now time.Time,
	entropy io.Reader,
) (PaymentHeaders, error) {
	return constructPaymentHeaders(ctx, w, rawURL, sats, serverIdentityKey, now, entropy)
}

// ParseTarget exposes parseTarget, returning the origin and path.
func ParseTarget(rawURL string) (string, string, error) {
	target, err := parseTarget(rawURL)

	return target.origin, target.path, err
}

// SetClock replaces the paywall clock. Call it before serving requests.
func (p *Paywall) SetClock(now func() time.Time) {
	p.now = now
}

// SetClock replaces the client clock. Call it before sending requests.
func (c *Client) SetClock(now func() time.Time) {
	c.now = now
}

// SetEntropy replaces the client nonce entropy source. Call it before sending requests.
func (c *Client) SetEntropy(r io.Reader) {
	c.entropy = r
}

// CacheLen reports the number of cached responses, expired or not.
func (c *Client) CacheLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.cache)
}
