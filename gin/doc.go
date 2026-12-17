// Package pay402gin provides BRC-121 payment middleware for the Gin web framework.
//
// The middleware is a thin adapter over pay402.Paywall: it reads the request
// path and x-bsv-* headers, asks Paywall.Evaluate for a decision, and turns that
// decision into a Gin response. Pricing, validation, logging and identity-key
// caching all live in the shared Paywall.
//
// Key features include:
// - Middleware: a gin.HandlerFunc that serves free routes, charges priced routes and answers 402 challenges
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
//	r := gin.New()
//	r.Use(pay402gin.Middleware(pw))
//	r.GET("/article", func(c *gin.Context) {
//	    payment, _ := pay402gin.PaymentFromContext(c)
//	    c.String(http.StatusOK, "paid in %s", payment.TXID)
//	})
//
// Important notes:
// - The payment is stored in the request context, so pay402.PaymentFromContext(c.Request.Context())
// works too, including in code that only receives a context.Context.
// - A wallet failure aborts with 500 and records the error with c.Error for logging middleware.
//
// This package is a separate Go module (github.com/bsv-blockchain/go-402-pay/gin)
// so the core module does not depend on Gin.
package pay402gin
