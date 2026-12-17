package pay402echo_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	pay402echo "github.com/bsv-blockchain/go-402-pay/echo"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// errWalletDown simulates a wallet backend failure.
var errWalletDown = errors.New("wallet down")

// ctxKey marks a request context value set by an upstream middleware.
type ctxKey struct{}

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

// paymentHandler reports the payment seen by a route.
func paymentHandler(c *echo.Context) error {
	payment, ok := pay402echo.PaymentFromContext(c)
	if !ok {
		return c.String(http.StatusOK, "free")
	}

	fromCtx, _ := pay402.PaymentFromContext(c.Request().Context())
	same := "false"

	if fromCtx == payment {
		same = "true"
	}

	return c.String(http.StatusOK, "paid "+payment.TXID+" same="+same)
}

// newServer mounts the middleware with /free and /paid routes; handled errors land in errs.
func newServer(pw *pay402.Paywall, errs *[]error) *echo.Echo {
	e := echo.New()
	fallback := echo.DefaultHTTPErrorHandler(false)
	e.HTTPErrorHandler = func(c *echo.Context, err error) {
		if errs != nil {
			*errs = append(*errs, err)
		}

		fallback(c, err)
	}

	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.SetRequest(c.Request().WithContext(context.WithValue(c.Request().Context(), ctxKey{}, "upstream")))

			return next(c)
		}
	})
	e.Use(pay402echo.Middleware(pw))
	e.GET("/free", paymentHandler)
	e.GET("/paid", paymentHandler)

	return e
}

// serve sends one GET to h.
func serve(t *testing.T, h http.Handler, path string, headers pay402.PaymentHeaders) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if headers != (pay402.PaymentHeaders{}) {
		headers.Apply(req.Header)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

// TestMiddlewarePanicsOnNilPaywall verifies misconfiguration fails at startup.
func TestMiddlewarePanicsOnNilPaywall(t *testing.T) {
	t.Parallel()

	assert.PanicsWithValue(t, "pay402echo: Middleware requires a non-nil *pay402.Paywall", func() {
		pay402echo.Middleware(nil)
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
			wantBody:   "{\"message\":\"Internal Server Error\"}\n",
			wantErr:    errWalletDown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := tt.wallet(t)

			var errs []error

			rec := serve(t, newServer(newPaywall(t, w, 250), &errs), tt.path, tt.headers)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, rec.Body.String())

			if tt.wantStatus == http.StatusPaymentRequired {
				assert.Equal(t, "250", rec.Header().Get(pay402.HeaderSats))
				assert.Equal(t, paytest.IdentityKey(t, w), rec.Header().Get(pay402.HeaderServer))
			}

			if tt.wantErr != nil {
				require.Len(t, errs, 1)
				require.ErrorIs(t, errs[0], tt.wantErr)

				var httpErr *echo.HTTPError
				require.ErrorAs(t, errs[0], &httpErr)
				assert.Equal(t, http.StatusInternalServerError, httpErr.Code)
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

	rec := serve(t, newServer(newPaywall(t, w, 100), nil), "/paid", paytest.Payment(t, 100, time.Now()))

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "upstream", seen)
}

// TestMiddlewareEndToEnd pays through pay402.Client against a verifying server wallet.
func TestMiddlewareEndToEnd(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(newServer(newPaywall(t, paytest.ReceivingWallet(t), 100), nil))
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
