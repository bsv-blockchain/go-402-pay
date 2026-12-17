package pay402echo

import (
	"github.com/labstack/echo/v5"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// Middleware returns Echo middleware that enforces BRC-121 payments with pw.
//
// This function performs the following steps for each request:
// - Evaluates the request path and payment headers with pw
// - Free: calls the next handler
// - Paid: stores the payment in the request context and calls the next handler
// - Payment required: responds 402 with the x-bsv-sats and x-bsv-server headers
// - Error: returns echo.ErrInternalServerError wrapping the cause
//
// Parameters:
// - pw: the paywall that prices and validates requests; must not be nil
//
// Returns:
// - echo.MiddlewareFunc: middleware for Echo.Use or a route group
//
// Notes:
// - Middleware panics if pw is nil, since that is a programming error caught at startup.
func Middleware(pw *pay402.Paywall) echo.MiddlewareFunc {
	if pw == nil {
		panic("pay402echo: Middleware requires a non-nil *pay402.Paywall")
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			r := c.Request()
			d := pw.Evaluate(r.Context(), r.URL.Path, pay402.HeadersFromRequest(r))

			switch d.Outcome {
			case pay402.OutcomeFree:
				return next(c)
			case pay402.OutcomePaid:
				c.SetRequest(r.WithContext(pay402.NewContext(r.Context(), d.Result)))

				return next(c)
			case pay402.OutcomePaymentRequired:
				pay402.Send402(c.Response(), d.IdentityKey, d.Price)

				return nil
			case pay402.OutcomeError:
			}

			return echo.ErrInternalServerError.Wrap(d.Err)
		}
	}
}

// PaymentFromContext returns the payment Middleware accepted for this request.
//
// Parameters:
// - c: the Echo context of the current request
//
// Returns:
// - *pay402.PaymentResult: the accepted payment, including the price charged
// - bool: false when the request carried no accepted payment (for example a free route)
func PaymentFromContext(c *echo.Context) (*pay402.PaymentResult, bool) {
	return pay402.PaymentFromContext(c.Request().Context())
}
