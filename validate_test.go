package pay402_test

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-sdk/transaction"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// errWalletDown simulates a wallet backend failure.
var errWalletDown = errors.New("wallet down")

// fixedNow() returns the clock reading used by deterministic tests.
func fixedNow() time.Time {
	return time.UnixMilli(1_750_000_000_000)
}

// msString formats t as the x-bsv-time wire value.
func msString(t time.Time) string {
	return strconv.FormatInt(t.UnixMilli(), 10)
}

// TestValidatePaymentAccepts verifies a valid payment returns the full result.
func TestValidatePaymentAccepts(t *testing.T) {
	t.Parallel()

	beef, txid := paytest.BEEF(t, 150)
	w := paytest.AcceptingWallet(t)

	var got wallet.InternalizeActionArgs

	w.OnInternalizeAction().Expect(func(_ context.Context, args wallet.InternalizeActionArgs, _ string) {
		got = args
	}).ReturnSuccess(&wallet.InternalizeActionResult{Accepted: true})

	result, err := pay402.ValidatePaymentAt(t.Context(), w, paytest.Headers(beef, fixedNow()), "/article", 100, 0, fixedNow())

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, &pay402.PaymentResult{
		SatoshisPaid: 150, Price: 100, SenderIdentityKey: paytest.SenderKey(), TXID: txid,
	}, result)

	require.Len(t, got.Outputs, 1)
	assert.Equal(t, "Payment for /article", got.Description)
	assert.Equal(t, uint32(0), got.Outputs[0].OutputIndex)
	assert.Equal(t, wallet.InternalizeProtocolWalletPayment, got.Outputs[0].Protocol)
	require.NotNil(t, got.Outputs[0].PaymentRemittance)
	assert.Equal(t, []byte("nonce123"), got.Outputs[0].PaymentRemittance.DerivationPrefix)
	assert.Equal(t, []byte(msString(fixedNow())), got.Outputs[0].PaymentRemittance.DerivationSuffix)
	assert.Equal(t, paytest.SenderKey(), got.Outputs[0].PaymentRemittance.SenderIdentityKey.ToDERHex())
}

// TestValidatePaymentUsesWallClock verifies the exported function accepts a payment made just now.
func TestValidatePaymentUsesWallClock(t *testing.T) {
	t.Parallel()

	h := paytest.Payment(t, 100, time.Now())

	result, err := pay402.ValidatePayment(t.Context(), paytest.AcceptingWallet(t), h, "/", 100, time.Minute)

	require.NoError(t, err)
	assert.Equal(t, uint64(100), result.SatoshisPaid)
}

// TestValidatePaymentRejects covers every rejection path and its sentinel error.
func TestValidatePaymentRejects(t *testing.T) {
	t.Parallel()

	beef, _ := paytest.BEEF(t, 100)
	multi, _ := paytest.BEEF(t, 10, 100)

	emptyRaw, err := transaction.NewBeefV2().Bytes()
	require.NoError(t, err)

	empty := base64.StdEncoding.EncodeToString(emptyRaw)

	tests := []struct {
		name    string
		mutate  func(*pay402.PaymentHeaders)
		price   uint64
		window  time.Duration
		wallet  func(*testing.T) wallet.Interface
		wantErr error
	}{
		{
			name:    "missing headers",
			mutate:  func(h *pay402.PaymentHeaders) { h.Nonce = "" },
			wantErr: pay402.ErrMissingPaymentHeaders,
		},
		{
			name:    "non-numeric time",
			mutate:  func(h *pay402.PaymentHeaders) { h.Time = "yesterday" },
			wantErr: pay402.ErrInvalidTimestamp,
		},
		{
			name:    "time past the default window",
			mutate:  func(h *pay402.PaymentHeaders) { h.Time = msString(fixedNow().Add(-31 * time.Second)) },
			wantErr: pay402.ErrPaymentExpired,
		},
		{
			name:    "time ahead of the default window",
			mutate:  func(h *pay402.PaymentHeaders) { h.Time = msString(fixedNow().Add(31 * time.Second)) },
			wantErr: pay402.ErrPaymentExpired,
		},
		{
			name:    "time past a custom window",
			mutate:  func(h *pay402.PaymentHeaders) { h.Time = msString(fixedNow().Add(-6 * time.Second)) },
			window:  5 * time.Second,
			wantErr: pay402.ErrPaymentExpired,
		},
		{
			name:    "extreme negative time does not overflow",
			mutate:  func(h *pay402.PaymentHeaders) { h.Time = "-9223372036854775808" },
			wantErr: pay402.ErrPaymentExpired,
		},
		{
			name:    "extreme positive time does not overflow",
			mutate:  func(h *pay402.PaymentHeaders) { h.Time = "9223372036854775807" },
			wantErr: pay402.ErrPaymentExpired,
		},
		{
			name:    "beef not base64",
			mutate:  func(h *pay402.PaymentHeaders) { h.BEEF = "not base64!!" },
			wantErr: pay402.ErrInvalidBEEF,
		},
		{
			name:    "beef not a transaction",
			mutate:  func(h *pay402.PaymentHeaders) { h.BEEF = "AAAA" },
			wantErr: pay402.ErrInvalidBEEF,
		},
		{
			name:    "beef without transactions",
			mutate:  func(h *pay402.PaymentHeaders) { h.BEEF = empty },
			wantErr: pay402.ErrInvalidBEEF,
		},
		{
			name:    "vout not a number",
			mutate:  func(h *pay402.PaymentHeaders) { h.Vout = "first" },
			wantErr: pay402.ErrInvalidOutputIndex,
		},
		{
			name:    "vout negative",
			mutate:  func(h *pay402.PaymentHeaders) { h.Vout = "-1" },
			wantErr: pay402.ErrInvalidOutputIndex,
		},
		{
			name:    "vout beyond uint32",
			mutate:  func(h *pay402.PaymentHeaders) { h.Vout = "4294967296" },
			wantErr: pay402.ErrInvalidOutputIndex,
		},
		{
			name:    "vout out of range",
			mutate:  func(h *pay402.PaymentHeaders) { h.Vout = "1" },
			wantErr: pay402.ErrInvalidOutputIndex,
		},
		{
			name:    "output below price",
			price:   101,
			wantErr: pay402.ErrInsufficientPayment,
		},
		{
			name:    "selected output below price",
			mutate:  func(h *pay402.PaymentHeaders) { h.BEEF = multi },
			wantErr: pay402.ErrInsufficientPayment,
		},
		{
			name:    "sender not a public key",
			mutate:  func(h *pay402.PaymentHeaders) { h.Sender = "02deadbeef" },
			wantErr: pay402.ErrInvalidSenderKey,
		},
		{
			name:    "nonce not base64",
			mutate:  func(h *pay402.PaymentHeaders) { h.Nonce = "%%%" },
			wantErr: pay402.ErrInvalidNonce,
		},
		{
			name:    "wallet declines (replay)",
			wallet:  func(t *testing.T) wallet.Interface { return paytest.RejectingWallet(t) },
			wantErr: pay402.ErrPaymentNotAccepted,
		},
		{
			name:    "wallet fails",
			wallet:  func(t *testing.T) wallet.Interface { return paytest.InternalizeErrorWallet(t, errWalletDown) },
			wantErr: errWalletDown,
		},
		{
			name: "wallet returns nothing",
			wallet: func(t *testing.T) wallet.Interface {
				w := paytest.Wallet(t)
				w.OnInternalizeAction().ReturnSuccess(nil)

				return w
			},
			wantErr: pay402.ErrEmptyWalletResult,
		},
		{
			name:    "nil wallet",
			wallet:  func(*testing.T) wallet.Interface { return nil },
			wantErr: pay402.ErrNilWallet,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := paytest.Headers(beef, fixedNow())
			if tt.mutate != nil {
				tt.mutate(&h)
			}

			price := tt.price
			if price == 0 {
				price = 100
			}

			var w wallet.Interface = paytest.AcceptingWallet(t)
			if tt.wallet != nil {
				w = tt.wallet(t)
			}

			result, err := pay402.ValidatePaymentAt(t.Context(), w, h, "/", price, tt.window, fixedNow())

			require.ErrorIs(t, err, tt.wantErr)
			assert.Nil(t, result)
		})
	}
}

// TestValidatePaymentWindowBoundary verifies the window is inclusive on both sides.
func TestValidatePaymentWindowBoundary(t *testing.T) {
	t.Parallel()

	beef, _ := paytest.BEEF(t, 100)

	for _, offset := range []time.Duration{-pay402.DefaultPaymentWindow, pay402.DefaultPaymentWindow} {
		h := paytest.Headers(beef, fixedNow().Add(offset))

		_, err := pay402.ValidatePaymentAt(t.Context(), paytest.AcceptingWallet(t), h, "/", 100, 0, fixedNow())

		require.NoError(t, err, "offset %s", offset)
	}
}

// TestValidatePaymentWrapsInternalizeFailure verifies wallet errors carry both sentinels.
func TestValidatePaymentWrapsInternalizeFailure(t *testing.T) {
	t.Parallel()

	h := paytest.Payment(t, 100, fixedNow())

	_, err := pay402.ValidatePaymentAt(
		t.Context(), paytest.InternalizeErrorWallet(t, errWalletDown), h, "/", 100, 0, fixedNow(),
	)

	require.ErrorIs(t, err, pay402.ErrInternalizeFailed)
	require.ErrorIs(t, err, errWalletDown)
}

// TestValidatePaymentRejectsBeforeWallet verifies malformed payments never reach the wallet.
func TestValidatePaymentRejectsBeforeWallet(t *testing.T) {
	t.Parallel()

	w := paytest.Wallet(t)
	w.OnInternalizeAction().Do(func(context.Context, wallet.InternalizeActionArgs, string) (*wallet.InternalizeActionResult, error) {
		t.Error("InternalizeAction must not be called for a malformed payment")

		return nil, errWalletDown
	})

	h := paytest.Payment(t, 100, fixedNow())
	h.Vout = "9"

	_, err := pay402.ValidatePaymentAt(t.Context(), w, h, "/", 100, 0, fixedNow())

	require.ErrorIs(t, err, pay402.ErrInvalidOutputIndex)
}
