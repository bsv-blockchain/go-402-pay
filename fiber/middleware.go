package pay402fiber

import (
	"strconv"

	"github.com/gofiber/fiber/v3"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// Middleware returns a Fiber handler that enforces BRC-121 payments with pw.
//
// This function performs the following steps for each request:
// - Evaluates the request path and payment headers with pw
// - Free: calls the next handler
// - Paid: stores the payment in c.Context() and calls the next handler
// - Payment required: responds 402 with the x-bsv-sats and x-bsv-server headers
// - Error: returns fiber.ErrInternalServerError (the Paywall has already logged the cause)
//
// Parameters:
// - pw: the paywall that prices and validates requests; must not be nil
//
// Returns:
// - fiber.Handler: middleware for App.Use or a route group
//
// Notes:
// - Middleware panics if pw is nil, since that is a programming error caught at startup.
func Middleware(pw *pay402.Paywall) fiber.Handler {
	if pw == nil {
		panic("pay402fiber: Middleware requires a non-nil *pay402.Paywall")
	}

	return func(c fiber.Ctx) error {
		ctx := c.Context()
		d := pw.Evaluate(ctx, c.Path(), pay402.HeadersFrom(func(name string) string { return c.Get(name) }))

		switch d.Outcome {
		case pay402.OutcomeFree:
			return c.Next()
		case pay402.OutcomePaid:
			c.SetContext(pay402.NewContext(ctx, d.Result))

			return c.Next()
		case pay402.OutcomePaymentRequired:
			c.Set(pay402.HeaderSats, strconv.FormatUint(d.Price, 10))
			c.Set(pay402.HeaderServer, d.IdentityKey)

			return c.SendStatus(fiber.StatusPaymentRequired)
		case pay402.OutcomeError:
		}

		// Return the bare sentinel: fiber.DefaultErrorHandler writes err.Error() to
		// the client, and the wallet error must not leak. Paywall logged it already.
		return fiber.ErrInternalServerError
	}
}

// PaymentFromContext returns the payment Middleware accepted for this request.
//
// Parameters:
// - c: the Fiber context of the current request
//
// Returns:
// - *pay402.PaymentResult: the accepted payment, including the price charged
// - bool: false when the request carried no accepted payment (for example a free route)
func PaymentFromContext(c fiber.Ctx) (*pay402.PaymentResult, bool) {
	return pay402.PaymentFromContext(c.Context())
}
