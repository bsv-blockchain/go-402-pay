package pay402

import "errors"

// Payment validation errors. ValidatePayment and Paywall.Evaluate wrap these
// with request-specific detail; match them with errors.Is.
var (
	// ErrMissingPaymentHeaders reports that one or more x-bsv-* payment headers are absent.
	ErrMissingPaymentHeaders = errors.New("pay402: missing payment headers")

	// ErrInvalidTimestamp reports an x-bsv-time value that is not a decimal integer.
	ErrInvalidTimestamp = errors.New("pay402: invalid payment timestamp")

	// ErrPaymentExpired reports a payment timestamp outside the server's payment window.
	ErrPaymentExpired = errors.New("pay402: payment timestamp outside the payment window")

	// ErrInvalidBEEF reports an x-bsv-beef value that is not base64 BEEF holding a transaction.
	ErrInvalidBEEF = errors.New("pay402: invalid BEEF payment transaction")

	// ErrInvalidOutputIndex reports an x-bsv-vout value that does not name an output of the transaction.
	ErrInvalidOutputIndex = errors.New("pay402: invalid payment output index")

	// ErrInsufficientPayment reports a payment output worth less than the price.
	ErrInsufficientPayment = errors.New("pay402: payment output below the price")

	// ErrInvalidSenderKey reports an x-bsv-sender value that is not a valid public key.
	ErrInvalidSenderKey = errors.New("pay402: invalid sender identity key")

	// ErrInvalidNonce reports an x-bsv-nonce value that is not valid base64.
	ErrInvalidNonce = errors.New("pay402: invalid payment nonce")

	// ErrPaymentNotAccepted reports that the server wallet declined the payment,
	// which is how a replayed transaction is detected.
	ErrPaymentNotAccepted = errors.New("pay402: payment not accepted by the wallet")

	// ErrInternalizeFailed reports that the server wallet failed to internalize the payment.
	ErrInternalizeFailed = errors.New("pay402: failed to internalize payment")
)

// Configuration and wallet errors.
var (
	// ErrNilWallet reports a missing wallet.Interface.
	ErrNilWallet = errors.New("pay402: wallet is required")

	// ErrNilPriceFunc reports a Paywall configured without a price function.
	ErrNilPriceFunc = errors.New("pay402: price function is required")

	// ErrIdentityKeyUnavailable reports that the server wallet could not supply its identity key.
	ErrIdentityKeyUnavailable = errors.New("pay402: server identity key unavailable")

	// ErrEmptyWalletResult reports a wallet call that returned neither a result nor an error.
	ErrEmptyWalletResult = errors.New("pay402: wallet returned an empty result")
)

// Client errors.
var (
	// ErrInvalidURL reports a payment target URL without a host.
	ErrInvalidURL = errors.New("pay402: invalid payment URL")

	// ErrInvalidServerKey reports an x-bsv-server value that is not a valid public key.
	ErrInvalidServerKey = errors.New("pay402: invalid server identity key")

	// ErrZeroAmount reports a payment request for zero satoshis.
	ErrZeroAmount = errors.New("pay402: payment amount must be greater than zero")
)
