package pay402echo_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/labstack/echo/v5"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	pay402echo "github.com/bsv-blockchain/go-402-pay/echo"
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

	e := echo.New()
	e.Use(pay402echo.Middleware(pw))
	e.GET("/", func(c *echo.Context) error { return c.String(http.StatusOK, "home") })
	e.GET("/article", func(c *echo.Context) error {
		payment, _ := pay402echo.PaymentFromContext(c)

		return c.String(http.StatusOK, "article paid in "+payment.TXID)
	})

	for _, path := range []string{"/", "/article"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
		fmt.Printf("%s %d sats=%q\n", path, rec.Code, rec.Header().Get(pay402.HeaderSats))
	}

	// Output:
	// / 200 sats=""
	// /article 402 sats="100"
}
