package pay402fiber_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// newRequestCtx builds a reusable fasthttp request context for path.
func newRequestCtx(path string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.Header.SetMethod(fasthttp.MethodGet)
	ctx.Request.SetRequestURI(path)

	return ctx
}

// BenchmarkMiddlewareFree measures a free route through the Fiber middleware.
func BenchmarkMiddlewareFree(b *testing.B) {
	handler := newApp(newPaywall(b, paytest.AcceptingWallet(b), 100), nil).Handler()
	ctx := newRequestCtx("/free")

	b.ReportAllocs()

	for b.Loop() {
		ctx.Response.Reset()
		handler(ctx)
	}
}

// BenchmarkMiddlewarePaid measures accepting a payment through the Fiber middleware (wallet call mocked).
func BenchmarkMiddlewarePaid(b *testing.B) {
	handler := newApp(newPaywall(b, paytest.AcceptingWallet(b), 100), nil).Handler()
	h := paytest.Payment(b, 100, time.Now())
	ctx := newRequestCtx("/paid")

	for name, value := range map[string]string{
		pay402.HeaderSender: h.Sender, pay402.HeaderBeef: h.BEEF, pay402.HeaderNonce: h.Nonce,
		pay402.HeaderTime: h.Time, pay402.HeaderVout: h.Vout,
	} {
		ctx.Request.Header.Set(name, value)
	}

	handler(ctx)
	require.Equal(b, fasthttp.StatusOK, ctx.Response.StatusCode())

	b.ReportAllocs()

	for b.Loop() {
		ctx.Response.Reset()
		handler(ctx)
	}
}
