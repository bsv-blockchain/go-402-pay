package pay402echo_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// BenchmarkMiddlewareFree measures a free route through the Echo middleware.
func BenchmarkMiddlewareFree(b *testing.B) {
	e := newServer(newPaywall(b, paytest.AcceptingWallet(b), 100), nil)

	b.ReportAllocs()

	for b.Loop() {
		e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/free", nil))
	}
}

// BenchmarkMiddlewarePaid measures accepting a payment through the Echo middleware (wallet call mocked).
func BenchmarkMiddlewarePaid(b *testing.B) {
	e := newServer(newPaywall(b, paytest.AcceptingWallet(b), 100), nil)
	h := paytest.Payment(b, 100, time.Now())

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/paid", nil)
		h.Apply(req.Header)
		e.ServeHTTP(httptest.NewRecorder(), req)
	}
}
