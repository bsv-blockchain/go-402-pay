package pay402

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"time"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/transaction"
	"github.com/bsv-blockchain/go-sdk/wallet"
)

// PaymentResult describes a payment the server wallet accepted.
type PaymentResult struct {
	// SatoshisPaid is the value of the payment output, which may exceed Price.
	SatoshisPaid uint64
	// Price is the amount the endpoint charged, in satoshis.
	Price uint64
	// SenderIdentityKey is the client's identity public key (DER hex).
	SenderIdentityKey string
	// TXID is the payment transaction ID (hex).
	TXID string
}

// payment is a decoded, structurally valid payment that is ready for the wallet.
type payment struct {
	beef        []byte
	txid        string
	outputIndex uint32
	satoshis    uint64
	remittance  *wallet.Payment
}

// ValidatePayment checks a BRC-121 payment and internalizes it into the server wallet.
//
// This function performs the following steps:
// - Requires all five payment headers
// - Rejects timestamps more than window away from the current time, in either direction
// - Decodes the BEEF and checks that output Vout pays at least price satoshis
// - Decodes the sender key and nonce into a BRC-29 payment remittance
// - Calls InternalizeAction; the wallet accepts the payment or reports a replay
//
// Parameters:
// - ctx: controls cancellation of the wallet call
// - w: the server wallet that receives the payment
// - h: the payment headers from the request
// - path: the request path, recorded in the wallet action description
// - price: the required amount in satoshis
// - window: the allowed clock skew; values <= 0 use DefaultPaymentWindow
//
// Returns:
// - *PaymentResult: the accepted payment
// - error: wraps one of the validation sentinels (ErrMissingPaymentHeaders through
// ErrInternalizeFailed) or ErrNilWallet; the result is nil whenever err is non-nil
//
// Side Effects:
// - On success the wallet records the transaction and the payment output.
//
// Notes:
// - Paywall.Evaluate calls this for you; use it directly only for custom integrations.
func ValidatePayment(
	ctx context.Context,
	w wallet.Interface,
	h PaymentHeaders,
	path string,
	price uint64,
	window time.Duration,
) (*PaymentResult, error) {
	return validatePayment(ctx, w, h, path, price, window, time.Now())
}

// validatePayment is ValidatePayment with an explicit clock reading.
func validatePayment(
	ctx context.Context,
	w wallet.Interface,
	h PaymentHeaders,
	path string,
	price uint64,
	window time.Duration,
	now time.Time,
) (*PaymentResult, error) {
	if w == nil {
		return nil, ErrNilWallet
	}

	p, err := decodePayment(h, price, window, now)
	if err != nil {
		return nil, err
	}

	if err = internalize(ctx, w, p, path); err != nil {
		return nil, err
	}

	return &PaymentResult{
		SatoshisPaid:      p.satoshis,
		Price:             price,
		SenderIdentityKey: h.Sender,
		TXID:              p.txid,
	}, nil
}

// decodePayment runs every check that needs no wallet, cheapest first.
func decodePayment(h PaymentHeaders, price uint64, window time.Duration, now time.Time) (*payment, error) {
	if !h.Complete() {
		return nil, ErrMissingPaymentHeaders
	}

	if err := checkTimestamp(h.Time, window, now); err != nil {
		return nil, err
	}

	beef, tx, txid, err := decodeBEEF(h.BEEF)
	if err != nil {
		return nil, err
	}

	index, satoshis, err := selectOutput(tx, h.Vout)
	if err != nil {
		return nil, err
	}

	if satoshis < price {
		return nil, fmt.Errorf("%w: output %d holds %d sats, price is %d", ErrInsufficientPayment, index, satoshis, price)
	}

	remittance, err := decodeRemittance(h)
	if err != nil {
		return nil, err
	}

	return &payment{beef: beef, txid: txid, outputIndex: index, satoshis: satoshis, remittance: remittance}, nil
}

// checkTimestamp rejects a timestamp outside [now-window, now+window].
// Comparing against the bounds, rather than taking |now-ts|, cannot overflow
// for any int64 the client sends.
func checkTimestamp(raw string, window time.Duration, now time.Time) error {
	ts, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: %q", ErrInvalidTimestamp, raw)
	}

	if window <= 0 {
		window = DefaultPaymentWindow
	}

	nowMs, windowMs := now.UnixMilli(), window.Milliseconds()
	if ts < nowMs-windowMs || ts > nowMs+windowMs {
		return fmt.Errorf("%w: timestamp %d, server time %d, window %s", ErrPaymentExpired, ts, nowMs, window)
	}

	return nil
}

// decodeBEEF decodes the base64 BEEF and returns its raw bytes, subject transaction and txid.
func decodeBEEF(raw string) ([]byte, *transaction.Transaction, string, error) {
	beef, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidBEEF, err)
	}

	_, tx, txid, err := transaction.ParseBeef(beef)
	if err != nil {
		return nil, nil, "", fmt.Errorf("%w: %w", ErrInvalidBEEF, err)
	}

	if tx == nil || txid == nil {
		return nil, nil, "", fmt.Errorf("%w: no subject transaction", ErrInvalidBEEF)
	}

	return beef, tx, txid.String(), nil
}

// selectOutput parses the output index and returns it with the output's value.
func selectOutput(tx *transaction.Transaction, raw string) (uint32, uint64, error) {
	index, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %q", ErrInvalidOutputIndex, raw)
	}

	if index >= uint64(len(tx.Outputs)) {
		return 0, 0, fmt.Errorf("%w: %d, transaction has %d outputs", ErrInvalidOutputIndex, index, len(tx.Outputs))
	}

	return uint32(index), tx.Outputs[index].Satoshis, nil
}

// decodeRemittance builds the BRC-29 remittance the wallet uses to derive the
// payment key. The suffix is the raw x-bsv-time bytes, so the wallet's key ID
// base64(prefix) + " " + base64(suffix) matches the one the client derived.
func decodeRemittance(h PaymentHeaders) (*wallet.Payment, error) {
	sender, err := ec.PublicKeyFromString(h.Sender)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSenderKey, err)
	}

	prefix, err := base64.StdEncoding.DecodeString(h.Nonce)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidNonce, err)
	}

	return &wallet.Payment{
		DerivationPrefix:  prefix,
		DerivationSuffix:  []byte(h.Time),
		SenderIdentityKey: sender,
	}, nil
}

// internalize hands the payment to the wallet. A wallet that has already seen
// the transaction reports Accepted=false, which is the replay defense.
func internalize(ctx context.Context, w wallet.Interface, p *payment, path string) error {
	res, err := w.InternalizeAction(ctx, wallet.InternalizeActionArgs{
		Tx:          p.beef,
		Description: "Payment for " + path,
		Outputs: []wallet.InternalizeOutput{{
			OutputIndex:       p.outputIndex,
			Protocol:          wallet.InternalizeProtocolWalletPayment,
			PaymentRemittance: p.remittance,
		}},
	}, "")
	if err != nil {
		return fmt.Errorf("%w: txid %s: %w", ErrInternalizeFailed, p.txid, err)
	}

	if res == nil {
		return fmt.Errorf("%w: txid %s: %w", ErrInternalizeFailed, p.txid, ErrEmptyWalletResult)
	}

	if !res.Accepted {
		return fmt.Errorf("%w: txid %s", ErrPaymentNotAccepted, p.txid)
	}

	return nil
}
