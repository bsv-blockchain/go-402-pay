package pay402

import "context"

// paymentContextKey is the unexported context key type for accepted payments,
// so no other package can read or overwrite the value.
type paymentContextKey struct{}

// NewContext returns a copy of ctx that carries an accepted payment.
//
// Parameters:
// - ctx: the parent context
// - result: the accepted payment, as returned by ValidatePayment
//
// Returns:
// - context.Context: a child context from which PaymentFromContext returns result
//
// Notes:
// - Paywall.Middleware and the framework adapters call this for every paid request;
// call it yourself only when you validate payments manually.
func NewContext(ctx context.Context, result *PaymentResult) context.Context {
	return context.WithValue(ctx, paymentContextKey{}, result)
}

// PaymentFromContext returns the payment accepted for the current request.
//
// Parameters:
// - ctx: a request context, typically r.Context() inside a handler
//
// Returns:
// - *PaymentResult: the accepted payment, including the price charged
// - bool: false when the request carried no accepted payment (for example a free route)
func PaymentFromContext(ctx context.Context) (*PaymentResult, bool) {
	result, ok := ctx.Value(paymentContextKey{}).(*PaymentResult)
	if !ok || result == nil {
		return nil, false
	}

	return result, true
}
