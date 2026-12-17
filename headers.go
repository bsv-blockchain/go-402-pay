package pay402

import "net/http"

// PaymentHeaders holds the five BRC-121 client-to-server header values.
//
// The client produces them with ConstructPaymentHeaders; the server reads them
// with HeadersFromRequest (net/http) or HeadersFrom (any framework). Values are
// kept exactly as they travel on the wire.
type PaymentHeaders struct {
	// Sender is the client's identity public key (x-bsv-sender, DER hex).
	Sender string
	// BEEF is the base64-encoded BEEF payment transaction (x-bsv-beef).
	BEEF string
	// Nonce is the base64-encoded derivation prefix (x-bsv-nonce).
	Nonce string
	// Time is the Unix millisecond timestamp as a decimal string (x-bsv-time).
	Time string
	// Vout is the payment output index as a decimal string (x-bsv-vout).
	Vout string
}

// HeadersFrom reads the payment headers through a header lookup function.
//
// Parameters:
// - get: returns the value of the named request header, or "" when absent
//
// Returns:
// - PaymentHeaders: the raw header values; absent headers are empty strings
//
// Notes:
// - Framework adapters pass their own lookup, for example func(k string) string { return c.Get(k) }.
func HeadersFrom(get func(name string) string) PaymentHeaders {
	return PaymentHeaders{
		Sender: get(HeaderSender),
		BEEF:   get(HeaderBeef),
		Nonce:  get(HeaderNonce),
		Time:   get(HeaderTime),
		Vout:   get(HeaderVout),
	}
}

// HeadersFromRequest reads the payment headers from a net/http request.
//
// Parameters:
// - r: the incoming request
//
// Returns:
// - PaymentHeaders: the raw header values; absent headers are empty strings
func HeadersFromRequest(r *http.Request) PaymentHeaders {
	return HeadersFrom(r.Header.Get)
}

// Apply sets the payment headers on dst, replacing any existing values.
//
// Parameters:
// - dst: the header map to write, typically an outgoing request's Header
//
// Side Effects:
// - Mutates dst.
func (h PaymentHeaders) Apply(dst http.Header) {
	dst.Set(HeaderSender, h.Sender)
	dst.Set(HeaderBeef, h.BEEF)
	dst.Set(HeaderNonce, h.Nonce)
	dst.Set(HeaderTime, h.Time)
	dst.Set(HeaderVout, h.Vout)
}

// Complete reports whether all five payment headers are present.
func (h PaymentHeaders) Complete() bool {
	return h.Sender != "" && h.BEEF != "" && h.Nonce != "" && h.Time != "" && h.Vout != ""
}

// PaymentHeaderNames returns the five client-to-server payment header names.
//
// Returns:
// - []string: x-bsv-sender, x-bsv-beef, x-bsv-nonce, x-bsv-time and x-bsv-vout
//
// Notes:
// - Add these to a CORS policy's allowed request headers so cross-origin
// browser clients may send a payment. A fresh slice is returned on every call.
func PaymentHeaderNames() []string {
	return []string{HeaderSender, HeaderBeef, HeaderNonce, HeaderTime, HeaderVout}
}

// ChallengeHeaderNames returns the two server-to-client challenge header names.
//
// Returns:
// - []string: x-bsv-sats and x-bsv-server
//
// Notes:
// - Add these to a CORS policy's exposed headers so cross-origin browser
// clients can read a 402 challenge. A fresh slice is returned on every call.
func ChallengeHeaderNames() []string {
	return []string{HeaderSats, HeaderServer}
}
