package pay402_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// flatPrice prices every path at sats.
func flatPrice(sats uint64) pay402.PriceFunc {
	return func(string) uint64 { return sats }
}

// discardLogger returns a logger that drops every record.
func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

// newPaywall builds a Paywall on a fixed clock with a discarding logger.
func newPaywall(t *testing.T, w wallet.Interface, price pay402.PriceFunc) *pay402.Paywall {
	t.Helper()

	pw, err := pay402.NewPaywall(pay402.Options{Wallet: w, CalculatePrice: price, Logger: discardLogger()})
	require.NoError(t, err)
	pw.SetClock(fixedNow)

	return pw
}

// okHandler responds 200 with the payment TXID, or "free" when unpaid.
func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := pay402.PaymentFromContext(r.Context()); ok {
			_, _ = io.WriteString(w, "paid "+p.TXID+" "+strconv.FormatUint(p.Price, 10))

			return
		}

		_, _ = io.WriteString(w, "free")
	})
}

// serve runs one request through handler and returns the recorder.
func serve(t *testing.T, handler http.Handler, h pay402.PaymentHeaders) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/article", nil)
	if h != (pay402.PaymentHeaders{}) {
		h.Apply(req.Header)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

// TestNewPaywallValidatesOptions verifies required options are enforced.
func TestNewPaywallValidatesOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		opts    func(*testing.T) pay402.Options
		wantErr error
	}{
		{
			name:    "nil wallet",
			opts:    func(*testing.T) pay402.Options { return pay402.Options{CalculatePrice: flatPrice(1)} },
			wantErr: pay402.ErrNilWallet,
		},
		{
			name: "nil price func",
			opts: func(t *testing.T) pay402.Options {
				return pay402.Options{Wallet: paytest.Wallet(t)}
			},
			wantErr: pay402.ErrNilPriceFunc,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pw, err := pay402.NewPaywall(tt.opts(t))

			require.ErrorIs(t, err, tt.wantErr)
			assert.Nil(t, pw)
		})
	}
}

// TestNewPaywallDefaults verifies the default window and logger apply.
func TestNewPaywallDefaults(t *testing.T) {
	t.Parallel()

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: paytest.AcceptingWallet(t), CalculatePrice: flatPrice(100), Logger: discardLogger(),
	})
	require.NoError(t, err)
	pw.SetClock(fixedNow)

	inside := paytest.Payment(t, 100, fixedNow().Add(-pay402.DefaultPaymentWindow))
	outside := paytest.Payment(t, 100, fixedNow().Add(-pay402.DefaultPaymentWindow-time.Millisecond))

	assert.Equal(t, pay402.OutcomePaid, pw.Evaluate(t.Context(), "/", inside).Outcome)
	assert.Equal(t, pay402.OutcomePaymentRequired, pw.Evaluate(t.Context(), "/", outside).Outcome)

	// A nil Logger falls back to slog.Default(); a free request logs nothing.
	quiet, err := pay402.NewPaywall(pay402.Options{Wallet: paytest.Wallet(t), CalculatePrice: flatPrice(0)})
	require.NoError(t, err)
	assert.Equal(t, pay402.OutcomeFree, quiet.Evaluate(t.Context(), "/", pay402.PaymentHeaders{}).Outcome)
}

// TestNewPaywallCustomWindow verifies Options.PaymentWindow is honored.
func TestNewPaywallCustomWindow(t *testing.T) {
	t.Parallel()

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: paytest.AcceptingWallet(t), CalculatePrice: flatPrice(100),
		PaymentWindow: time.Second, Logger: discardLogger(),
	})
	require.NoError(t, err)
	pw.SetClock(fixedNow)

	d := pw.Evaluate(t.Context(), "/", paytest.Payment(t, 100, fixedNow().Add(-2*time.Second)))

	assert.Equal(t, pay402.OutcomePaymentRequired, d.Outcome)
	require.ErrorIs(t, d.Err, pay402.ErrPaymentExpired)
}

// TestPaywallEvaluateOutcomes covers every Outcome Evaluate can produce.
func TestPaywallEvaluateOutcomes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		wallet      func(*testing.T) wallet.Interface
		price       uint64
		headers     func(*testing.T) pay402.PaymentHeaders
		wantOutcome pay402.Outcome
		wantErr     error
	}{
		{
			name:        "free path",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
			wantOutcome: pay402.OutcomeFree,
		},
		{
			name:        "no payment",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			price:       100,
			wantOutcome: pay402.OutcomePaymentRequired,
			wantErr:     pay402.ErrMissingPaymentHeaders,
		},
		{
			name:        "valid payment",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			price:       100,
			headers:     func(t *testing.T) pay402.PaymentHeaders { return paytest.Payment(t, 100, fixedNow()) },
			wantOutcome: pay402.OutcomePaid,
		},
		{
			name:        "underpayment",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			price:       100,
			headers:     func(t *testing.T) pay402.PaymentHeaders { return paytest.Payment(t, 99, fixedNow()) },
			wantOutcome: pay402.OutcomePaymentRequired,
			wantErr:     pay402.ErrInsufficientPayment,
		},
		{
			name:        "partial headers",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			price:       100,
			headers:     func(*testing.T) pay402.PaymentHeaders { return pay402.PaymentHeaders{Sender: paytest.SenderKey()} },
			wantOutcome: pay402.OutcomePaymentRequired,
			wantErr:     pay402.ErrMissingPaymentHeaders,
		},
		{
			name:        "replay",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.RejectingWallet(t) },
			price:       100,
			headers:     func(t *testing.T) pay402.PaymentHeaders { return paytest.Payment(t, 100, fixedNow()) },
			wantOutcome: pay402.OutcomePaymentRequired,
			wantErr:     pay402.ErrPaymentNotAccepted,
		},
		{
			name:        "identity key unavailable",
			wallet:      func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
			price:       100,
			wantOutcome: pay402.OutcomeError,
			wantErr:     pay402.ErrIdentityKeyUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := tt.wallet(t)
			pw := newPaywall(t, w, flatPrice(tt.price))

			var h pay402.PaymentHeaders
			if tt.headers != nil {
				h = tt.headers(t)
			}

			d := pw.Evaluate(t.Context(), "/article", h)

			assert.Equal(t, tt.wantOutcome, d.Outcome, d.Outcome.String())
			assert.Equal(t, tt.price, d.Price)
			assertDecisionError(t, d, tt.wantErr)
			assertDecisionData(t, d, w)
		})
	}
}

// assertDecisionError checks d.Err against want (nil means no error).
func assertDecisionError(t *testing.T, d pay402.Decision, want error) {
	t.Helper()

	if want == nil {
		require.NoError(t, d.Err)

		return
	}

	require.ErrorIs(t, d.Err, want)
}

// assertDecisionData checks that only the fields relevant to the outcome are set.
func assertDecisionData(t *testing.T, d pay402.Decision, w wallet.Interface) {
	t.Helper()

	switch d.Outcome {
	case pay402.OutcomePaymentRequired:
		assert.Equal(t, paytest.IdentityKey(t, w), d.IdentityKey)
		assert.Nil(t, d.Result)
	case pay402.OutcomePaid:
		require.NotNil(t, d.Result)
		assert.Equal(t, d.Price, d.Result.Price)
		assert.Empty(t, d.IdentityKey)
	case pay402.OutcomeFree, pay402.OutcomeError:
		assert.Empty(t, d.IdentityKey)
		assert.Nil(t, d.Result)
	}
}

// TestPaywallEvaluateFreePathSkipsWallet verifies a free route never calls the wallet.
func TestPaywallEvaluateFreePathSkipsWallet(t *testing.T) {
	t.Parallel()

	w := paytest.Wallet(t)
	w.OnGetPublicKey().Do(func(context.Context, wallet.GetPublicKeyArgs, string) (*wallet.GetPublicKeyResult, error) {
		t.Error("free route must not call GetPublicKey")

		return nil, errWalletDown
	})

	pw := newPaywall(t, w, func(path string) uint64 {
		if path == "/free" {
			return 0
		}

		return 100
	})

	assert.Equal(t, pay402.OutcomeFree, pw.Evaluate(t.Context(), "/free", pay402.PaymentHeaders{}).Outcome)
}

// TestPaywallEvaluateLogging verifies accept, reject and failure log levels.
func TestPaywallEvaluateLogging(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		wallet    func(*testing.T) wallet.Interface
		pay       bool
		wantLevel string
		wantMsg   string
	}{
		{
			name: "accepted", pay: true, wantLevel: "INFO", wantMsg: "pay402: payment accepted",
			wallet: func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
		},
		{
			name: "rejected", pay: true, wantLevel: "WARN", wantMsg: "pay402: payment rejected",
			wallet: func(t *testing.T) wallet.Interface { return paytest.RejectingWallet(t) },
		},
		{
			name: "identity failure", wantLevel: "ERROR", wantMsg: "pay402: cannot issue payment challenge",
			wallet: func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			pw, err := pay402.NewPaywall(pay402.Options{
				Wallet: tt.wallet(t), CalculatePrice: flatPrice(100),
				Logger: slog.New(slog.NewTextHandler(&buf, nil)),
			})
			require.NoError(t, err)
			pw.SetClock(fixedNow)

			var h pay402.PaymentHeaders
			if tt.pay {
				h = paytest.Payment(t, 100, fixedNow())
			}

			pw.Evaluate(t.Context(), "/article", h)

			assert.Contains(t, buf.String(), "level="+tt.wantLevel)
			assert.Contains(t, buf.String(), tt.wantMsg)
			assert.Contains(t, buf.String(), "path=/article")
		})
	}
}

// TestPaywallEvaluateChallengeIsSilent verifies a request without payment headers logs nothing.
func TestPaywallEvaluateChallengeIsSilent(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: paytest.AcceptingWallet(t), CalculatePrice: flatPrice(100),
		Logger: slog.New(slog.NewTextHandler(&buf, nil)),
	})
	require.NoError(t, err)

	pw.Evaluate(t.Context(), "/article", pay402.PaymentHeaders{})

	assert.Empty(t, buf.String())
}

// TestPaywallMiddleware verifies the HTTP response for each outcome.
func TestPaywallMiddleware(t *testing.T) {
	t.Parallel()

	beef, txid := paytest.BEEF(t, 100)

	tests := []struct {
		name       string
		wallet     func(*testing.T) wallet.Interface
		price      uint64
		headers    pay402.PaymentHeaders
		wantStatus int
		wantBody   string
	}{
		{
			name:       "free",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			wantStatus: http.StatusOK,
			wantBody:   "free",
		},
		{
			name:       "challenge",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			price:      250,
			wantStatus: http.StatusPaymentRequired,
		},
		{
			name:       "paid",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) },
			price:      100,
			headers:    paytest.Headers(beef, fixedNow()),
			wantStatus: http.StatusOK,
			wantBody:   "paid " + txid + " 100",
		},
		{
			name:       "rejected",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.RejectingWallet(t) },
			price:      100,
			headers:    paytest.Headers(beef, fixedNow()),
			wantStatus: http.StatusPaymentRequired,
		},
		{
			name:       "wallet failure",
			wallet:     func(t *testing.T) wallet.Interface { return paytest.IdentityErrorWallet(t, errWalletDown) },
			price:      100,
			wantStatus: http.StatusInternalServerError,
			wantBody:   "Internal Server Error\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := tt.wallet(t)
			rec := serve(t, newPaywall(t, w, flatPrice(tt.price)).Middleware(okHandler()), tt.headers)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, rec.Body.String())

			if tt.wantStatus == http.StatusPaymentRequired {
				assert.Equal(t, strconv.FormatUint(tt.price, 10), rec.Header().Get(pay402.HeaderSats))
				assert.Equal(t, paytest.IdentityKey(t, w), rec.Header().Get(pay402.HeaderServer))
			}
		})
	}
}

// TestDecisionZeroValueFailsClosed verifies an uninitialized Decision means error, never free.
func TestDecisionZeroValueFailsClosed(t *testing.T) {
	t.Parallel()

	var d pay402.Decision

	assert.Equal(t, pay402.OutcomeError, d.Outcome)
}

// countingIdentityWallet returns a wallet whose identity key lookups are counted.
func countingIdentityWallet(t *testing.T, w *wallet.TestWallet) (string, *atomic.Int32) {
	t.Helper()

	res, err := w.GetPublicKey(t.Context(), wallet.GetPublicKeyArgs{IdentityKey: true}, "")
	require.NoError(t, err)

	calls := new(atomic.Int32)

	w.OnGetPublicKey().Do(func(context.Context, wallet.GetPublicKeyArgs, string) (*wallet.GetPublicKeyResult, error) {
		calls.Add(1)

		return res, nil
	})

	return res.PublicKey.ToDERHex(), calls
}

// TestPaywallIdentityKeyCachesSuccess verifies the identity key is fetched once.
func TestPaywallIdentityKeyCachesSuccess(t *testing.T) {
	t.Parallel()

	w := paytest.Wallet(t)
	want, calls := countingIdentityWallet(t, w)
	pw := newPaywall(t, w, flatPrice(1))

	for range 3 {
		got, err := pw.IdentityKey(t.Context())
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}

	assert.Equal(t, int32(1), calls.Load())
}

// TestPaywallIdentityKeyRetriesAfterFailure verifies a failed fetch is not cached.
func TestPaywallIdentityKeyRetriesAfterFailure(t *testing.T) {
	t.Parallel()

	w := paytest.Wallet(t)
	want := paytest.IdentityKey(t, w)
	pw := newPaywall(t, w, flatPrice(1))

	w.OnGetPublicKey().ReturnError(errWalletDown)

	_, err := pw.IdentityKey(t.Context())
	require.ErrorIs(t, err, pay402.ErrIdentityKeyUnavailable)
	require.ErrorIs(t, err, errWalletDown)

	w.OnGetPublicKey().Reset()

	got, err := pw.IdentityKey(t.Context())
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// TestPaywallIdentityKeyEmptyResult verifies a nil wallet result is an error, not a panic.
func TestPaywallIdentityKeyEmptyResult(t *testing.T) {
	t.Parallel()

	w := paytest.Wallet(t)
	w.OnGetPublicKey().ReturnSuccess(nil)

	_, err := newPaywall(t, w, flatPrice(1)).IdentityKey(t.Context())

	require.ErrorIs(t, err, pay402.ErrIdentityKeyUnavailable)
	require.ErrorIs(t, err, pay402.ErrEmptyWalletResult)
}

// TestPaywallConcurrentRequests runs many parallel requests (meaningful under -race):
// the identity key is fetched exactly once and every request gets a correct response.
func TestPaywallConcurrentRequests(t *testing.T) {
	t.Parallel()

	const workers = 64

	w := paytest.AcceptingWallet(t)
	want, calls := countingIdentityWallet(t, w)
	handler := newPaywall(t, w, flatPrice(100)).Middleware(okHandler())

	payments := make([]pay402.PaymentHeaders, workers)
	for i := range payments {
		if i%2 == 0 {
			payments[i] = paytest.Payment(t, 100, fixedNow())
		}
	}

	var wg sync.WaitGroup

	for i := range workers {
		wg.Go(func() {
			rec := serve(t, handler, payments[i])

			if payments[i] == (pay402.PaymentHeaders{}) {
				assert.Equal(t, http.StatusPaymentRequired, rec.Code)
				assert.Equal(t, want, rec.Header().Get(pay402.HeaderServer))

				return
			}

			assert.Equal(t, http.StatusOK, rec.Code)
		})
	}

	wg.Wait()

	assert.Equal(t, int32(1), calls.Load())
}

// TestOutcomeString verifies the log names of each outcome.
func TestOutcomeString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		outcome pay402.Outcome
		want    string
	}{
		{outcome: pay402.OutcomeError, want: "error"},
		{outcome: pay402.OutcomeFree, want: "free"},
		{outcome: pay402.OutcomePaid, want: "paid"},
		{outcome: pay402.OutcomePaymentRequired, want: "payment-required"},
		{outcome: pay402.Outcome(42), want: "Outcome(42)"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.outcome.String())
		})
	}
}

// TestSend402 verifies the challenge status and headers.
func TestSend402(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()

	pay402.Send402(rec, "server-key", 18_446_744_073_709_551_615)

	assert.Equal(t, http.StatusPaymentRequired, rec.Code)
	assert.Equal(t, "18446744073709551615", rec.Header().Get(pay402.HeaderSats))
	assert.Equal(t, "server-key", rec.Header().Get(pay402.HeaderServer))
	assert.Empty(t, rec.Body.String())
}
