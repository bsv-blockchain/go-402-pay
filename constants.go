package pay402

import (
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet"
)

// BRC-121 HTTP header names. Server-to-client headers travel on a 402
// response; client-to-server headers carry the payment on the retried request.
const (
	// HeaderPrefix is the common prefix for all BRC-121 HTTP headers.
	HeaderPrefix = "x-bsv-"

	// HeaderSats carries the required satoshi amount in a 402 response.
	HeaderSats = "x-bsv-sats"
	// HeaderServer carries the server's identity public key (DER hex) in a 402 response.
	HeaderServer = "x-bsv-server"

	// HeaderBeef carries the base64-encoded BEEF payment transaction.
	HeaderBeef = "x-bsv-beef"
	// HeaderSender carries the client's identity public key (DER hex).
	HeaderSender = "x-bsv-sender"
	// HeaderNonce carries the base64-encoded derivation prefix (8 random bytes).
	HeaderNonce = "x-bsv-nonce"
	// HeaderTime carries the payment's Unix millisecond timestamp as a decimal string.
	HeaderTime = "x-bsv-time"
	// HeaderVout carries the payment output index as a decimal string.
	HeaderVout = "x-bsv-vout"
)

// Protocol defaults and the wallet metadata attached to payments.
const (
	// DefaultPaymentWindow is how far a payment timestamp may drift from the
	// server clock, in either direction, before the payment is rejected.
	DefaultPaymentWindow = 30 * time.Second

	// DefaultCacheTimeout is how long Client serves a paid GET response from its cache.
	DefaultCacheTimeout = 30 * time.Minute

	// PaymentLabel is the action label and output tag the client attaches to payments.
	PaymentLabel = "402-payment"

	// PaymentOutputDescription is the output description the client attaches to payments.
	PaymentOutputDescription = "402 web payment"

	// brc29ProtocolName is the BRC-29 payment key derivation protocol name.
	brc29ProtocolName = "3241645161d8"

	// nonceSize is the number of random bytes in a payment derivation prefix.
	nonceSize = 8

	// maxDrainBytes bounds how much of a discarded 402 body is read for connection reuse.
	maxDrainBytes = 64 << 10
)

// BRC29Protocol returns the BRC-42 key derivation protocol used for BRC-29 payments.
//
// Returns:
// - wallet.Protocol: security level 2 (every app and counterparty), protocol "3241645161d8"
//
// Notes:
// - A fresh value is returned on every call so callers cannot mutate shared state.
func BRC29Protocol() wallet.Protocol {
	return wallet.Protocol{
		SecurityLevel: wallet.SecurityLevelEveryAppAndCounterparty,
		Protocol:      brc29ProtocolName,
	}
}
