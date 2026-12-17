// Package paytest provides shared test fixtures for the pay402 module and its
// framework adapter modules: BEEF payment builders, header builders and
// pre-configured wallets.
//
// The package is internal, so only code under github.com/bsv-blockchain/go-402-pay
// (including the echo, fiber and gin adapter modules) can import it.
//
// Key features include:
// - BEEF and Headers build structurally valid payments for server tests
// - AcceptingWallet, RejectingWallet and friends script InternalizeAction outcomes
// - PayingWallet and ReceivingWallet form a real client/server pair: the
// receiving wallet re-derives the BRC-29 payment key and rejects replays,
// so a round trip through them proves protocol compatibility
package paytest

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-sdk/chainhash"
	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/script"
	"github.com/bsv-blockchain/go-sdk/transaction"
	"github.com/bsv-blockchain/go-sdk/transaction/template/p2pkh"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// SenderKey returns the identity key (DER hex) used as x-bsv-sender in
// fixtures: the public key of private key 1, the secp256k1 generator point.
// It is derived rather than written out so secret scanners stay quiet.
func SenderKey() string {
	_, pub := ec.PrivateKeyFromBytes([]byte{1})

	return pub.ToDERHex()
}

// ErrWrongPaymentKey is returned by ReceivingWallet when the payment output
// does not pay the key derived from the remittance.
var ErrWrongPaymentKey = errors.New("paytest: payment output does not pay the derived key")

// BEEF returns a base64 BEEF holding one transaction with an output per
// satoshi amount, and that transaction's txid.
func BEEF(t testing.TB, outputs ...uint64) (string, string) {
	t.Helper()

	scripts := make([][]byte, len(outputs))
	for i := range scripts {
		scripts[i] = []byte{script.Op1}
	}

	raw, txid, err := buildBEEF(0, outputs, scripts)
	require.NoError(t, err)

	return base64.StdEncoding.EncodeToString(raw), txid
}

// Headers returns complete payment headers for beef, paying output 0 at now.
func Headers(beef string, now time.Time) pay402.PaymentHeaders {
	return pay402.PaymentHeaders{
		Sender: SenderKey(),
		BEEF:   beef,
		Nonce:  base64.StdEncoding.EncodeToString([]byte("nonce123")),
		Time:   strconv.FormatInt(now.UnixMilli(), 10),
		Vout:   "0",
	}
}

// Payment returns complete payment headers for a fresh one-output BEEF worth sats.
func Payment(t testing.TB, sats uint64, now time.Time) pay402.PaymentHeaders {
	t.Helper()

	beef, _ := BEEF(t, sats)

	return Headers(beef, now)
}

// Wallet returns a TestWallet for a random key that does not log. The
// go-sdk TestWallet otherwise logs every call through t.Log, which floods
// benchmark and fuzz output.
func Wallet(t testing.TB) *wallet.TestWallet {
	t.Helper()

	return wallet.NewTestWalletForRandomKey(t, quiet)
}

// AcceptingWallet returns a wallet whose InternalizeAction accepts every payment.
func AcceptingWallet(t testing.TB) *wallet.TestWallet {
	t.Helper()

	w := Wallet(t)
	w.OnInternalizeAction().ReturnSuccess(&wallet.InternalizeActionResult{Accepted: true})

	return w
}

// RejectingWallet returns a wallet whose InternalizeAction reports Accepted=false, as for a replay.
func RejectingWallet(t testing.TB) *wallet.TestWallet {
	t.Helper()

	w := Wallet(t)
	w.OnInternalizeAction().ReturnSuccess(&wallet.InternalizeActionResult{Accepted: false})

	return w
}

// InternalizeErrorWallet returns a wallet whose InternalizeAction fails with err.
func InternalizeErrorWallet(t testing.TB, err error) *wallet.TestWallet {
	t.Helper()

	w := Wallet(t)
	w.OnInternalizeAction().ReturnError(err)

	return w
}

// IdentityErrorWallet returns a wallet whose GetPublicKey fails with err.
func IdentityErrorWallet(t testing.TB, err error) *wallet.TestWallet {
	t.Helper()

	w := Wallet(t)
	w.OnGetPublicKey().ReturnError(err)

	return w
}

// IdentityKey returns w's identity key (DER hex).
func IdentityKey(t testing.TB, w wallet.Interface) string {
	t.Helper()

	res, err := w.GetPublicKey(t.Context(), wallet.GetPublicKeyArgs{IdentityKey: true}, "")
	require.NoError(t, err)

	return res.PublicKey.ToDERHex()
}

// PayingWallet returns a client wallet whose CreateAction builds a BEEF
// transaction with exactly the requested outputs. Key derivation is real.
func PayingWallet(t testing.TB) *wallet.TestWallet {
	t.Helper()

	w := Wallet(t)

	var calls atomic.Uint32

	w.OnCreateAction().Do(func(_ context.Context, args wallet.CreateActionArgs, _ string) (*wallet.CreateActionResult, error) {
		sats := make([]uint64, len(args.Outputs))
		scripts := make([][]byte, len(args.Outputs))

		for i, out := range args.Outputs {
			sats[i], scripts[i] = out.Satoshis, out.LockingScript
		}

		raw, txid, err := buildBEEF(calls.Add(1), sats, scripts)
		if err != nil {
			return nil, err
		}

		hash, err := chainhash.NewHashFromHex(txid)
		if err != nil {
			return nil, fmt.Errorf("paytest: txid: %w", err)
		}

		return &wallet.CreateActionResult{Txid: *hash, Tx: raw}, nil
	})

	return w
}

// ReceivingWallet returns a server wallet whose InternalizeAction behaves like
// a real one for wallet payments: it derives the BRC-29 key from the
// remittance, requires the output to pay it, and rejects transactions it has
// already accepted.
func ReceivingWallet(t testing.TB) *wallet.TestWallet {
	t.Helper()

	key, err := ec.NewPrivateKey()
	require.NoError(t, err)

	w := wallet.NewTestWallet(t, key, quiet)
	deriver := wallet.NewKeyDeriver(key)

	var (
		mu   sync.Mutex
		seen = make(map[string]bool)
	)

	w.OnInternalizeAction().Do(func(_ context.Context, args wallet.InternalizeActionArgs, _ string) (*wallet.InternalizeActionResult, error) {
		txid, err := verifyPayment(deriver, args)
		if err != nil {
			return nil, err
		}

		mu.Lock()
		defer mu.Unlock()

		if seen[txid] {
			return &wallet.InternalizeActionResult{Accepted: false}, nil
		}

		seen[txid] = true

		return &wallet.InternalizeActionResult{Accepted: true}, nil
	})

	return w
}

// verifyPayment checks that the first internalized output pays the key the
// receiver derives from its remittance, and returns the transaction ID.
func verifyPayment(deriver *wallet.KeyDeriver, args wallet.InternalizeActionArgs) (string, error) {
	_, tx, txid, err := transaction.ParseBeef(args.Tx)
	if err != nil {
		return "", fmt.Errorf("paytest: parse beef: %w", err)
	}

	out := args.Outputs[0]
	rem := out.PaymentRemittance
	keyID := base64.StdEncoding.EncodeToString(rem.DerivationPrefix) + " " +
		base64.StdEncoding.EncodeToString(rem.DerivationSuffix)

	priv, err := deriver.DerivePrivateKey(pay402.BRC29Protocol(), keyID, wallet.Counterparty{
		Type:         wallet.CounterpartyTypeOther,
		Counterparty: rem.SenderIdentityKey,
	})
	if err != nil {
		return "", fmt.Errorf("paytest: derive key: %w", err)
	}

	want, err := P2PKH(priv.PubKey())
	if err != nil {
		return "", err
	}

	if !bytes.Equal(tx.Outputs[out.OutputIndex].LockingScript.Bytes(), want) {
		return "", ErrWrongPaymentKey
	}

	return txid.String(), nil
}

// P2PKH returns the P2PKH locking script paying pub.
func P2PKH(pub *ec.PublicKey) ([]byte, error) {
	address, err := script.NewAddressFromPublicKey(pub, true)
	if err != nil {
		return nil, fmt.Errorf("paytest: address: %w", err)
	}

	lock, err := p2pkh.Lock(address)
	if err != nil {
		return nil, fmt.Errorf("paytest: lock: %w", err)
	}

	return lock.Bytes(), nil
}

// quiet configures a TestWallet to discard its logs.
func quiet(opts *wallet.TestWalletOpts) {
	opts.Logger = slog.New(slog.DiscardHandler)
}

// buildBEEF builds a V2 BEEF holding one transaction. salt varies the input so
// otherwise identical transactions get distinct txids.
func buildBEEF(salt uint32, sats []uint64, scripts [][]byte) ([]byte, string, error) {
	tx := transaction.NewTransaction()
	tx.AddInput(&transaction.TransactionInput{
		SourceTXID:       &chainhash.Hash{},
		SourceTxOutIndex: salt,
		UnlockingScript:  script.NewFromBytes([]byte{script.Op0}),
		SequenceNumber:   transaction.DefaultSequenceNumber,
	})

	for i, amount := range sats {
		tx.AddOutput(&transaction.TransactionOutput{
			Satoshis:      amount,
			LockingScript: script.NewFromBytes(scripts[i]),
		})
	}

	beef := transaction.NewBeefV2()
	if _, err := beef.MergeRawTx(tx.Bytes(), nil); err != nil {
		return nil, "", fmt.Errorf("paytest: merge tx: %w", err)
	}

	raw, err := beef.Bytes()
	if err != nil {
		return nil, "", fmt.Errorf("paytest: encode beef: %w", err)
	}

	return raw, tx.TxID().String(), nil
}
