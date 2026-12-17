package pay402fiber_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/gofiber/fiber/v3"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	pay402fiber "github.com/bsv-blockchain/go-402-pay/fiber"
)

// ExampleMiddleware charges 100 sats for /article and serves / for free.
func ExampleMiddleware() {
	key, err := ec.NewPrivateKey()
	if err != nil {
		fmt.Println(err)

		return
	}

	// Use a full BRC-100 wallet in production; this one can only report its identity key.
	serverWallet, err := wallet.NewCompletedProtoWallet(key)
	if err != nil {
		fmt.Println(err)

		return
	}

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: serverWallet,
		CalculatePrice: func(path string) uint64 {
			if path == "/article" {
				return 100
			}

			return 0
		},
	})
	if err != nil {
		fmt.Println(err)

		return
	}

	app := fiber.New()
	app.Use(pay402fiber.Middleware(pw))
	app.Get("/", func(c fiber.Ctx) error { return c.SendString("home") })
	app.Get("/article", func(c fiber.Ctx) error {
		payment, _ := pay402fiber.PaymentFromContext(c)

		return c.SendString("article paid in " + payment.TXID)
	})

	for _, path := range []string{"/", "/article"} {
		res, testErr := app.Test(httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
		if testErr != nil {
			fmt.Println(testErr)

			return
		}

		_ = res.Body.Close()

		fmt.Printf("%s %d sats=%q\n", path, res.StatusCode, res.Header.Get(pay402.HeaderSats))
	}

	// Output:
	// / 200 sats=""
	// /article 402 sats="100"
}
