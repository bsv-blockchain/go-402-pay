package pay402fiber_test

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
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	pay402fiber "github.com/bsv-blockchain/go-402-pay/fiber"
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
func paymentHandler(c fiber.Ctx) error {
	payment, ok := pay402fiber.PaymentFromContext(c)
	if !ok {
		return c.SendString("free")
	}

	fromCtx, _ := pay402.PaymentFromContext(c.Context())
	same := "false"

	if fromCtx == payment {
		same = "true"
	}

	return c.SendString("paid " + payment.TXID + " same=" + same)
}

// newApp mounts the middleware with /free and /paid routes; handled errors land in errs.
func newApp(pw *pay402.Paywall, errs *[]error) *fiber.App {
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c fiber.Ctx, err error) error {
			if errs != nil {
				*errs = append(*errs, err)
			}

			return fiber.DefaultErrorHandler(c, err)
		},
	})

	app.Use(func(c fiber.Ctx) error {
		c.SetContext(context.WithValue(c.Context(), ctxKey{}, "upstream"))

		return c.Next()
	})
	app.Use(pay402fiber.Middleware(pw))
	app.Get("/free", paymentHandler)
	app.Get("/paid", paymentHandler)

	return app
}

// result is a consumed app.Test response.
type result struct {
	status int
	header http.Header
	body   string
}

// serve sends one GET through app.Test.
func serve(t *testing.T, app *fiber.App, path string, h pay402.PaymentHeaders) result {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if h != (pay402.PaymentHeaders{}) {
		h.Apply(req.Header)
	}

	res, err := app.Test(req, fiber.TestConfig{Timeout: 0})
	require.NoError(t, err)

	defer func() { _ = res.Body.Close() }()

	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	return result{status: res.StatusCode, header: res.Header, body: string(body)}
}

// TestMiddlewarePanicsOnNilPaywall verifies misconfiguration fails at startup.
func TestMiddlewarePanicsOnNilPaywall(t *testing.T) {
	t.Parallel()

	assert.PanicsWithValue(t, "pay402fiber: Middleware requires a non-nil *pay402.Paywall", func() {
		pay402fiber.Middleware(nil)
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
			wantBody:   "Payment Required",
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
			wantBody:   "Payment Required",
		},
		{
			name:       "wallet failure",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
			path:       "/paid",
			wantStatus: http.StatusInternalServerError,
			wantBody:   "Internal Server Error",
			wantErr:    fiber.ErrInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := tt.wallet(t)

			var errs []error

			res := serve(t, newApp(newPaywall(t, w, 250), &errs), tt.path, tt.headers)

			assert.Equal(t, tt.wantStatus, res.status)
			assert.Equal(t, tt.wantBody, res.body)

			if tt.wantStatus == http.StatusPaymentRequired {
				assert.Equal(t, "250", res.header.Get(pay402.HeaderSats))
				assert.Equal(t, paytest.IdentityKey(t, w), res.header.Get(pay402.HeaderServer))
			}

			if tt.wantErr != nil {
				require.Len(t, errs, 1)
				require.ErrorIs(t, errs[0], tt.wantErr)
				assert.NotContains(t, res.body, errWalletDown.Error(), "wallet errors must not reach the client")
			}
		})
	}
}

// TestMiddlewareUsesRequestContext verifies wallet calls receive c.Context()
// (with upstream values), not context.Background().
func TestMiddlewareUsesRequestContext(t *testing.T) {
	t.Parallel()

	w := paytest.AcceptingWallet(t)

	var seen any

	w.OnInternalizeAction().Do(func(ctx context.Context, _ wallet.InternalizeActionArgs, _ string) (*wallet.InternalizeActionResult, error) {
		seen = ctx.Value(ctxKey{})

		return &wallet.InternalizeActionResult{Accepted: true}, nil
	})

	res := serve(t, newApp(newPaywall(t, w, 100), nil), "/paid", paytest.Payment(t, 100, time.Now()))

	require.Equal(t, http.StatusOK, res.status)
	assert.Equal(t, "upstream", seen)
}

// TestMiddlewareEndToEnd pays through pay402.Client against a verifying server wallet.
func TestMiddlewareEndToEnd(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(adaptor.FiberApp(newApp(newPaywall(t, paytest.ReceivingWallet(t), 100), nil)))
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
