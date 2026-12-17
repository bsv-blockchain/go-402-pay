package pay402_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// benchPaywall builds a Paywall on a fixed clock for benchmarks.
func benchPaywall(b *testing.B, price uint64) *pay402.Paywall {
	b.Helper()

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: paytest.AcceptingWallet(b), CalculatePrice: flatPrice(price), Logger: discardLogger(),
	})
	require.NoError(b, err)
	pw.SetClock(fixedNow)

	return pw
}

// BenchmarkValidatePayment measures decoding and checking a payment (wallet call mocked).
func BenchmarkValidatePayment(b *testing.B) {
	w := paytest.AcceptingWallet(b)
	h := paytest.Payment(b, 100, fixedNow())

	b.ReportAllocs()

	for b.Loop() {
		if _, err := pay402.ValidatePaymentAt(b.Context(), w, h, "/", 100, 0, fixedNow()); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPaywallEvaluateFree measures the free-route fast path.
func BenchmarkPaywallEvaluateFree(b *testing.B) {
	pw := benchPaywall(b, 0)

	b.ReportAllocs()

	for b.Loop() {
		pw.Evaluate(b.Context(), "/free", pay402.PaymentHeaders{})
	}
}

// BenchmarkPaywallEvaluateChallenge measures issuing a 402 with a cached identity key.
func BenchmarkPaywallEvaluateChallenge(b *testing.B) {
	pw := benchPaywall(b, 100)

	b.ReportAllocs()

	for b.Loop() {
		pw.Evaluate(b.Context(), "/paid", pay402.PaymentHeaders{})
	}
}

// BenchmarkPaywallEvaluatePaid measures accepting a payment (wallet call mocked).
func BenchmarkPaywallEvaluatePaid(b *testing.B) {
	pw := benchPaywall(b, 100)
	h := paytest.Payment(b, 100, fixedNow())

	b.ReportAllocs()

	for b.Loop() {
		if d := pw.Evaluate(b.Context(), "/paid", h); d.Outcome != pay402.OutcomePaid {
			b.Fatal(d.Err)
		}
	}
}

// BenchmarkPaywallMiddleware measures a paid request through the net/http middleware.
func BenchmarkPaywallMiddleware(b *testing.B) {
	handler := benchPaywall(b, 100).Middleware(okHandler())
	h := paytest.Payment(b, 100, fixedNow())

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/paid", nil)
		h.Apply(req.Header)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
}

// BenchmarkConstructPaymentHeaders measures building a payment, including BRC-42 key derivation.
func BenchmarkConstructPaymentHeaders(b *testing.B) {
	w := paytest.PayingWallet(b)
	serverKey := paytest.IdentityKey(b, paytest.Wallet(b))
	entropy := bytes.Repeat([]byte{1}, 8)

	b.ReportAllocs()

	for b.Loop() {
		_, err := pay402.ConstructPaymentHeadersWith(
			b.Context(), w, "https://example.com/a", 100, serverKey, fixedNow(), bytes.NewReader(entropy),
		)
		if err != nil {
			b.Fatal(err)
		}
	}
}
