package pay402gin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/gin-gonic/gin"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	pay402gin "github.com/bsv-blockchain/go-402-pay/gin"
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

	r := gin.New()
	r.Use(pay402gin.Middleware(pw))
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, "home") })
	r.GET("/article", func(c *gin.Context) {
		payment, _ := pay402gin.PaymentFromContext(c)
		c.String(http.StatusOK, "article paid in %s", payment.TXID)
	})

	for _, path := range []string{"/", "/article"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
		fmt.Printf("%s %d sats=%q\n", path, rec.Code, rec.Header().Get(pay402.HeaderSats))
	}

	// Output:
	// / 200 sats=""
	// /article 402 sats="100"
}
