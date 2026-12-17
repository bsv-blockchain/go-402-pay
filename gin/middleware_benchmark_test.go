package pay402gin_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// BenchmarkMiddlewareFree measures a free route through the Gin middleware.
func BenchmarkMiddlewareFree(b *testing.B) {
	r := newRouter(newPaywall(b, paytest.AcceptingWallet(b), 100), nil)

	b.ReportAllocs()

	for b.Loop() {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/free", nil))
	}
}

// BenchmarkMiddlewarePaid measures accepting a payment through the Gin middleware (wallet call mocked).
func BenchmarkMiddlewarePaid(b *testing.B) {
	r := newRouter(newPaywall(b, paytest.AcceptingWallet(b), 100), nil)
	h := paytest.Payment(b, 100, time.Now())

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/paid", nil)
		h.Apply(req.Header)
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
}
