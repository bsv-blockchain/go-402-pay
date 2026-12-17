// Package pay402fiber provides BRC-121 payment middleware for the Fiber (v3) web framework.
//
// The middleware is a thin adapter over pay402.Paywall: it reads the request
// path and x-bsv-* headers, asks Paywall.Evaluate for a decision, and turns that
// decision into a Fiber response. Pricing, validation, logging and identity-key
// caching all live in the shared Paywall.
//
// Key features include:
// - Middleware: a fiber.Handler that serves free routes, charges priced routes and answers 402 challenges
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
//	app := fiber.New()
//	app.Use(pay402fiber.Middleware(pw))
//	app.Get("/article", func(c fiber.Ctx) error {
//	    payment, _ := pay402fiber.PaymentFromContext(c)
//	    return c.SendString("paid in " + payment.TXID)
//	})
//
// Important notes:
// - Wallet calls use c.Context(), and the payment is stored there, so
// pay402.PaymentFromContext(c.Context()) works too, including in code that
// only receives a context.Context.
// - A wallet failure returns fiber.ErrInternalServerError (500). The cause is
// logged by the Paywall and deliberately not returned, because Fiber's default
// error handler writes the error text to the client.
//
// This package is a separate Go module (github.com/bsv-blockchain/go-402-pay/fiber)
// so the core module does not depend on Fiber.
package pay402fiber
