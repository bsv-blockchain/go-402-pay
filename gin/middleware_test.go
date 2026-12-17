package pay402gin_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	pay402gin "github.com/bsv-blockchain/go-402-pay/gin"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// errWalletDown simulates a wallet backend failure.
var errWalletDown = errors.New("wallet down")

// ctxKey marks a request context value set by an upstream middleware.
type ctxKey struct{}

// TestMain silences Gin's debug-mode banner for tests and examples.
func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

// newPaywall builds a Paywall pricing /free at 0 and everything else at price.
func newPaywall(t testing.TB, w wallet.Interface, price uint64) *pay402.Paywall {
	t.Helper()

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: w,
		CalculatePrice: func(path string) uint64 {
			if path == "/free" {
				return 0
			}

			return price
		},
		PaymentWindow: time.Hour,
		Logger:        slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)

	return pw
}

// newRouter mounts the middleware with /free and /paid routes that report the payment.
func newRouter(pw *pay402.Paywall, errs *[]error) *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxKey{}, "upstream"))
		c.Next()

		if errs == nil {
			return
		}

		for _, e := range c.Errors {
			*errs = append(*errs, e.Err)
		}
	})
	r.Use(pay402gin.Middleware(pw))

	handler := func(c *gin.Context) {
		payment, ok := pay402gin.PaymentFromContext(c)
		if !ok {
			c.String(http.StatusOK, "free")

			return
		}

		fromCtx, _ := pay402.PaymentFromContext(c.Request.Context())
		c.String(http.StatusOK, "paid %s same=%t", payment.TXID, fromCtx == payment)
	}
	r.GET("/free", handler)
	r.GET("/paid", handler)

	return r
}

// serve sends one GET to r.
func serve(t *testing.T, r http.Handler, path string, h pay402.PaymentHeaders) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if h != (pay402.PaymentHeaders{}) {
		h.Apply(req.Header)
	}

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	return rec
}

// TestMiddlewarePanicsOnNilPaywall verifies misconfiguration fails at startup.
func TestMiddlewarePanicsOnNilPaywall(t *testing.T) {
	t.Parallel()

	assert.PanicsWithValue(t, "pay402gin: Middleware requires a non-nil *pay402.Paywall", func() {
		pay402gin.Middleware(nil)
	})
}

// TestMiddleware covers the response for every paywall outcome.
func TestMiddleware(t *testing.T) {
	t.Parallel()

	beef, txid := paytest.BEEF(t, 250)
	payment := paytest.Headers(beef, time.Now())

	tests := []struct {
		name       string
		wallet     func(*testing.T) wallet.Interface
		path       string
		headers    pay402.PaymentHeaders
		wantStatus int
		wantBody   string
		wantErr    error
	}{
		{
			name:       "free route",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
			path:       "/free",
			wantStatus: http.StatusOK,
			wantBody:   "free",
		},
		{
			name:       "challenge",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			path:       "/paid",
			wantStatus: http.StatusPaymentRequired,
		},
		{
			name:       "paid",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			path:       "/paid",
			headers:    payment,
			wantStatus: http.StatusOK,
			wantBody:   "paid " + txid + " same=true",
		},
		{
			name:       "replay rejected",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.RejectingWallet(t) },
			path:       "/paid",
			headers:    payment,
			wantStatus: http.StatusPaymentRequired,
		},
		{
			name:       "wallet failure",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
			path:       "/paid",
			wantStatus: http.StatusInternalServerError,
			wantErr:    errWalletDown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := tt.wallet(t)

			var errs []error

			rec := serve(t, newRouter(newPaywall(t, w, 250), &errs), tt.path, tt.headers)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, rec.Body.String())

			if tt.wantStatus == http.StatusPaymentRequired {
				assert.Equal(t, "250", rec.Header().Get(pay402.HeaderSats))
				assert.Equal(t, paytest.IdentityKey(t, w), rec.Header().Get(pay402.HeaderServer))
			}

			if tt.wantErr != nil {
				require.Len(t, errs, 1)
				require.ErrorIs(t, errs[0], tt.wantErr)
			}
		})
	}
}

// TestMiddlewareUsesRequestContext verifies wallet calls receive the request
// context (with upstream values), not context.Background().
func TestMiddlewareUsesRequestContext(t *testing.T) {
	t.Parallel()

	w := paytest.AcceptingWallet(t)

	var seen any

	w.OnInternalizeAction().Do(func(ctx context.Context, _ wallet.InternalizeActionArgs, _ string) (*wallet.InternalizeActionResult, error) {
		seen = ctx.Value(ctxKey{})

		return &wallet.InternalizeActionResult{Accepted: true}, nil
	})

	rec := serve(t, newRouter(newPaywall(t, w, 100), nil), "/paid", paytest.Payment(t, 100, time.Now()))

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "upstream", seen)
}

// TestMiddlewareEndToEnd pays through pay402.Client against a verifying server wallet.
func TestMiddlewareEndToEnd(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(newRouter(newPaywall(t, paytest.ReceivingWallet(t), 100), nil))
	t.Cleanup(srv.Close)

	client, err := pay402.NewClient(pay402.ClientOptions{Wallet: paytest.PayingWallet(t), HTTPClient: srv.Client()})
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/paid", nil)
	require.NoError(t, err)

	res, err := client.Do(req)
	require.NoError(t, err)

	defer func() { _ = res.Body.Close() }()

	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Contains(t, string(body), "paid ")
}
