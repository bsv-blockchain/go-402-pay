package pay402gin

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// Middleware returns a Gin handler that enforces BRC-121 payments with pw.
//
// This function performs the following steps for each request:
// - Evaluates the request path and payment headers with pw
// - Free: calls the next handler
// - Paid: stores the payment in the request context and calls the next handler
// - Payment required: aborts with 402 and the x-bsv-sats and x-bsv-server headers
// - Error: records the error with c.Error and aborts with 500
//
// Parameters:
// - pw: the paywall that prices and validates requests; must not be nil
//
// Returns:
// - gin.HandlerFunc: middleware for gin.Engine.Use or a route group
//
// Notes:
// - Middleware panics if pw is nil, since that is a programming error caught at startup.
func Middleware(pw *pay402.Paywall) gin.HandlerFunc {
	if pw == nil {
		panic("pay402gin: Middleware requires a non-nil *pay402.Paywall")
	}

	return func(c *gin.Context) {
		ctx := c.Request.Context()
		d := pw.Evaluate(ctx, c.Request.URL.Path, pay402.HeadersFromRequest(c.Request))

		switch d.Outcome {
		case pay402.OutcomeFree:
			c.Next()

			return
		case pay402.OutcomePaid:
			c.Request = c.Request.WithContext(pay402.NewContext(ctx, d.Result))
			c.Next()

			return
		case pay402.OutcomePaymentRequired:
			c.Header(pay402.HeaderSats, strconv.FormatUint(d.Price, 10))
			c.Header(pay402.HeaderServer, d.IdentityKey)
			c.AbortWithStatus(http.StatusPaymentRequired)

			return
		case pay402.OutcomeError:
		}

		if d.Err != nil {
			_ = c.Error(d.Err)
		}

		c.AbortWithStatus(http.StatusInternalServerError)
	}
}

// PaymentFromContext returns the payment Middleware accepted for this request.
//
// Parameters:
// - c: the Gin context of the current request
//
// Returns:
// - *pay402.PaymentResult: the accepted payment, including the price charged
// - bool: false when the request carried no accepted payment (for example a free route)
func PaymentFromContext(c *gin.Context) (*pay402.PaymentResult, bool) {
	return pay402.PaymentFromContext(c.Request.Context())
}
