package pay402_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// fullHeaders returns a PaymentHeaders value with every field set.
func fullHeaders() pay402.PaymentHeaders {
	return pay402.PaymentHeaders{Sender: "s", BEEF: "b", Nonce: "n", Time: "1", Vout: "0"}
}

// TestHeadersFromRequestReadsAllFields verifies every x-bsv-* header maps to its field.
func TestHeadersFromRequestReadsAllFields(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set(pay402.HeaderSender, "sender")
	req.Header.Set(pay402.HeaderBeef, "beef")
	req.Header.Set(pay402.HeaderNonce, "nonce")
	req.Header.Set(pay402.HeaderTime, "123")
	req.Header.Set(pay402.HeaderVout, "4")

	got := pay402.HeadersFromRequest(req)

	assert.Equal(t, pay402.PaymentHeaders{
		Sender: "sender", BEEF: "beef", Nonce: "nonce", Time: "123", Vout: "4",
	}, got)
}

// TestHeadersFromRequestMissingHeaders verifies absent headers read as empty strings.
func TestHeadersFromRequestMissingHeaders(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)

	assert.Equal(t, pay402.PaymentHeaders{}, pay402.HeadersFromRequest(req))
}

// TestHeadersFromUsesLookupFunction verifies HeadersFrom asks the lookup for each canonical name.
func TestHeadersFromUsesLookupFunction(t *testing.T) {
	t.Parallel()

	values := map[string]string{
		pay402.HeaderSender: "s", pay402.HeaderBeef: "b", pay402.HeaderNonce: "n",
		pay402.HeaderTime: "t", pay402.HeaderVout: "v",
	}

	got := pay402.HeadersFrom(func(name string) string { return values[name] })

	assert.Equal(t, pay402.PaymentHeaders{Sender: "s", BEEF: "b", Nonce: "n", Time: "t", Vout: "v"}, got)
}

// TestPaymentHeadersApplyRoundTrip verifies Apply writes headers HeadersFromRequest reads back.
func TestPaymentHeadersApplyRoundTrip(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set(pay402.HeaderVout, "stale")

	want := fullHeaders()
	want.Apply(req.Header)

	assert.Equal(t, want, pay402.HeadersFromRequest(req))
	assert.Len(t, req.Header.Values(pay402.HeaderVout), 1, "Apply must replace, not append")
}

// TestPaymentHeadersComplete verifies Complete requires every field.
func TestPaymentHeadersComplete(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*pay402.PaymentHeaders)
		want   bool
	}{
		{name: "all present", mutate: func(*pay402.PaymentHeaders) {}, want: true},
		{name: "missing sender", mutate: func(h *pay402.PaymentHeaders) { h.Sender = "" }},
		{name: "missing beef", mutate: func(h *pay402.PaymentHeaders) { h.BEEF = "" }},
		{name: "missing nonce", mutate: func(h *pay402.PaymentHeaders) { h.Nonce = "" }},
		{name: "missing time", mutate: func(h *pay402.PaymentHeaders) { h.Time = "" }},
		{name: "missing vout", mutate: func(h *pay402.PaymentHeaders) { h.Vout = "" }},
		{name: "all missing", mutate: func(h *pay402.PaymentHeaders) { *h = pay402.PaymentHeaders{} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := fullHeaders()
			tt.mutate(&h)
			assert.Equal(t, tt.want, h.Complete())
		})
	}
}
