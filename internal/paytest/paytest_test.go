package paytest_test

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/transaction"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// errWalletDown simulates a wallet backend failure.
var errWalletDown = errors.New("wallet down")

// parseBEEF decodes a base64 BEEF and returns its subject transaction.
func parseBEEF(t *testing.T, b64 string) (*transaction.Transaction, string) {
	t.Helper()

	raw, err := base64.StdEncoding.DecodeString(b64)
	require.NoError(t, err)

	_, tx, txid, err := transaction.ParseBeef(raw)
	require.NoError(t, err)
	require.NotNil(t, tx)

	return tx, txid.String()
}

// TestBEEFBuildsRequestedOutputs verifies output values and the returned txid.
func TestBEEFBuildsRequestedOutputs(t *testing.T) {
	t.Parallel()

	b64, txid := paytest.BEEF(t, 10, 20, 30)
	tx, parsedID := parseBEEF(t, b64)

	assert.Equal(t, txid, parsedID)
	require.Len(t, tx.Outputs, 3)
	assert.Equal(t, uint64(20), tx.Outputs[1].Satoshis)
}

// TestHeadersAndPaymentAreComplete verifies the header fixtures pass ValidatePayment.
func TestHeadersAndPaymentAreComplete(t *testing.T) {
	t.Parallel()

	now := time.Now()
	h := paytest.Payment(t, 100, now)

	assert.True(t, h.Complete())
	assert.Equal(t, paytest.SenderKey(), h.Sender)

	result, err := pay402.ValidatePayment(t.Context(), paytest.AcceptingWallet(t), h, "/", 100, 0)
	require.NoError(t, err)
	assert.Equal(t, uint64(100), result.SatoshisPaid)
}

// TestScriptedWallets verifies each canned InternalizeAction / GetPublicKey outcome.
func TestScriptedWallets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wallet  func(*testing.T) wallet.Interface
		wantErr error
	}{
		{name: "accepting", wallet: func(t *testing.T) wallet.Interface { return paytest.AcceptingWallet(t) }},
		{
			name:    "rejecting",
			wallet:  func(t *testing.T) wallet.Interface { return paytest.RejectingWallet(t) },
			wantErr: pay402.ErrPaymentNotAccepted,
		},
		{
			name:    "internalize error",
			wallet:  func(t *testing.T) wallet.Interface { return paytest.InternalizeErrorWallet(t, errWalletDown) },
			wantErr: errWalletDown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pay402.ValidatePayment(t.Context(), tt.wallet(t), paytest.Payment(t, 1, time.Now()), "/", 1, 0)

			if tt.wantErr == nil {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

// TestIdentityErrorWallet verifies GetPublicKey fails as configured.
func TestIdentityErrorWallet(t *testing.T) {
	t.Parallel()

	_, err := paytest.IdentityErrorWallet(t, errWalletDown).GetPublicKey(
		t.Context(), wallet.GetPublicKeyArgs{IdentityKey: true}, "",
	)

	require.ErrorIs(t, err, errWalletDown)
}

// TestIdentityKeyMatchesWallet verifies IdentityKey returns the wallet's DER hex key.
func TestIdentityKeyMatchesWallet(t *testing.T) {
	t.Parallel()

	key, err := ec.NewPrivateKey()
	require.NoError(t, err)

	w := wallet.NewTestWallet(t, key)

	assert.Equal(t, key.PubKey().ToDERHex(), paytest.IdentityKey(t, w))
}

// TestPayingWalletBuildsRequestedTransaction verifies CreateAction mirrors the
// requested outputs and gives every call a distinct txid.
func TestPayingWalletBuildsRequestedTransaction(t *testing.T) {
	t.Parallel()

	w := paytest.PayingWallet(t)
	args := wallet.CreateActionArgs{Outputs: []wallet.CreateActionOutput{
		{Satoshis: 42, LockingScript: []byte{0x51}},
	}}

	first, err := w.CreateAction(t.Context(), args, "")
	require.NoError(t, err)

	second, err := w.CreateAction(t.Context(), args, "")
	require.NoError(t, err)

	tx, txid := parseBEEF(t, base64.StdEncoding.EncodeToString(first.Tx))

	assert.Equal(t, first.Txid.String(), txid)
	assert.NotEqual(t, first.Txid, second.Txid)
	assert.Equal(t, uint64(42), tx.Outputs[0].Satoshis)
	assert.Equal(t, []byte{0x51}, tx.Outputs[0].LockingScript.Bytes())
}

// TestReceivingWalletAcceptsOnceAndRejectsReplay runs a real payment through the receiving wallet.
func TestReceivingWalletAcceptsOnceAndRejectsReplay(t *testing.T) {
	t.Parallel()

	server := paytest.ReceivingWallet(t)
	h, err := pay402.ConstructPaymentHeaders(
		t.Context(), paytest.PayingWallet(t), "https://example.com/a", 100, paytest.IdentityKey(t, server),
	)
	require.NoError(t, err)

	_, err = pay402.ValidatePayment(t.Context(), server, h, "/a", 100, 0)
	require.NoError(t, err)

	_, err = pay402.ValidatePayment(t.Context(), server, h, "/a", 100, 0)
	require.ErrorIs(t, err, pay402.ErrPaymentNotAccepted)
}

// TestReceivingWalletRejectsWrongKey verifies an output that pays someone else is refused.
func TestReceivingWalletRejectsWrongKey(t *testing.T) {
	t.Parallel()

	// paytest.Payment pays OP_1, not the derived key.
	_, err := pay402.ValidatePayment(t.Context(), paytest.ReceivingWallet(t), paytest.Payment(t, 100, time.Now()), "/", 100, 0)

	require.ErrorIs(t, err, paytest.ErrWrongPaymentKey)
}

// TestReceivingWalletRejectsInvalidBEEF verifies the wallet reports unparseable transactions.
func TestReceivingWalletRejectsInvalidBEEF(t *testing.T) {
	t.Parallel()

	_, err := paytest.ReceivingWallet(t).InternalizeAction(t.Context(), wallet.InternalizeActionArgs{
		Tx: []byte{0, 0, 0},
	}, "")

	require.Error(t, err)
}

// TestP2PKHIsStandardScript verifies the P2PKH helper's script shape.
func TestP2PKHIsStandardScript(t *testing.T) {
	t.Parallel()

	key, err := ec.NewPrivateKey()
	require.NoError(t, err)

	lock, err := paytest.P2PKH(key.PubKey())
	require.NoError(t, err)

	require.Len(t, lock, 25)
	assert.Equal(t, []byte{0x76, 0xa9, 0x14}, lock[:3])
	assert.Equal(t, []byte{0x88, 0xac}, lock[23:])
}

// TestWalletIsQuiet verifies Wallet returns a usable wallet.
func TestWalletIsQuiet(t *testing.T) {
	t.Parallel()

	assert.NotEmpty(t, paytest.IdentityKey(t, paytest.Wallet(t)))
}
