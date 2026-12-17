// Package main runs a net/http server that charges for one route with BRC-121 payments.
//
// It talks to a BRC-100 wallet over the HTTP wallet wire (go-sdk's default
// endpoint is http://localhost:3301), which receives the payments.
//
//	go run ./examples/server -addr :8402 -wallet http://localhost:3301
//
// Then request http://localhost:8402/article with the client example or the
// 402 browser extension; http://localhost:8402/ is free.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet/substrates"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

func main() {
	addr := flag.String("addr", ":8402", "listen address")
	walletURL := flag.String("wallet", "http://localhost:3301", "BRC-100 wallet wire endpoint")
	price := flag.Uint64("price", 100, "price of /article in satoshis")

	flag.Parse()

	if err := run(*addr, *walletURL, *price); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// run serves until interrupted.
func run(addr, walletURL string, price uint64) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: &substrates.WalletWireTransceiver{Wire: substrates.NewHTTPWalletWire("", walletURL, nil)},
		CalculatePrice: func(path string) uint64 {
			if path == "/article" {
				return price
			}

			return 0
		},
	})
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "This page is free. Try /article.")
	})
	mux.HandleFunc("/article", func(w http.ResponseWriter, r *http.Request) {
		payment, ok := pay402.PaymentFromContext(r.Context())
		if !ok {
			http.Error(w, "payment missing", http.StatusInternalServerError)

			return
		}

		_, _ = fmt.Fprintf(w, "Thanks for paying %d sats (txid %s).\n", payment.SatoshisPaid, payment.TXID)
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           pw.Middleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(_ net.Listener) context.Context { return ctx },
	}

	go func() {
		<-ctx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()

		_ = srv.Shutdown(shutdownCtx)
	}()

	slog.Info("listening", "addr", addr, "wallet", walletURL, "price", price)

	if err = srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}
