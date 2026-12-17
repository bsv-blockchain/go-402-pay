// Package pay402echo provides BRC-121 payment middleware for the Echo (v5) web framework.
//
// The middleware is a thin adapter over pay402.Paywall: it reads the request
// path and x-bsv-* headers, asks Paywall.Evaluate for a decision, and turns that
// decision into an Echo response. Pricing, validation, logging and identity-key
// caching all live in the shared Paywall.
//
// Key features include:
// - Middleware: an echo.MiddlewareFunc that serves free routes, charges priced routes and answers 402 challenges
// - PaymentFromContext: the accepted payment for the current request
//
// Usage examples:
//
//	pw, err := pay402.NewPaywall(pay402.Options{
//	    Wallet:         serverWallet,
//	    CalculatePrice: func(path string) uint64 { return 100 },
//	})
//	if err != nil {
//	    return err
//	}
//
//	e := echo.New()
//	e.Use(pay402echo.Middleware(pw))
//	e.GET("/article", func(c *echo.Context) error {
//	    payment, _ := pay402echo.PaymentFromContext(c)
//	    return c.String(http.StatusOK, "paid in "+payment.TXID)
//	})
//
// Important notes:
// - The payment is stored in the request context, so pay402.PaymentFromContext(c.Request().Context())
// works too, including in code that only receives a context.Context.
// - A wallet failure returns an *echo.HTTPError (500) wrapping the cause, so the
// application's HTTPErrorHandler formats and logs it.
//
// This package is a separate Go module (github.com/bsv-blockchain/go-402-pay/echo)
// so the core module does not depend on Echo.
package pay402echo
