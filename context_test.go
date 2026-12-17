package pay402_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// TestPaymentFromContextRoundTrip verifies NewContext stores what PaymentFromContext returns.
func TestPaymentFromContextRoundTrip(t *testing.T) {
	t.Parallel()

	want := &pay402.PaymentResult{SatoshisPaid: 150, Price: 100, SenderIdentityKey: "sender", TXID: "txid"}

	got, ok := pay402.PaymentFromContext(pay402.NewContext(t.Context(), want))

	require.True(t, ok)
	assert.Same(t, want, got)
}

// TestPaymentFromContextAbsent verifies contexts without a usable payment report none.
func TestPaymentFromContextAbsent(t *testing.T) {
	t.Parallel()

	type otherKey struct{}

	tests := []struct {
		name string
		ctx  func(context.Context) context.Context
	}{
		{name: "no value", ctx: func(ctx context.Context) context.Context { return ctx }},
		{name: "nil result", ctx: func(ctx context.Context) context.Context { return pay402.NewContext(ctx, nil) }},
		{name: "unrelated value", ctx: func(ctx context.Context) context.Context {
			return context.WithValue(ctx, otherKey{}, &pay402.PaymentResult{})
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := pay402.PaymentFromContext(tt.ctx(t.Context()))

			assert.False(t, ok)
			assert.Nil(t, got)
		})
	}
}
