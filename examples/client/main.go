// Package main fetches a BRC-121 paid URL, paying the 402 challenge automatically.
//
// It talks to a BRC-100 wallet over the HTTP wallet wire (go-sdk's default
// endpoint is http://localhost:3301), which funds the payment.
//
//	go run ./examples/client -url http://localhost:8402/article -wallet http://localhost:3301
package main

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/bsv-blockchain/go-sdk/wallet/substrates"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

func main() {
	target := flag.String("url", "http://localhost:8402/article", "URL to fetch")
	walletURL := flag.String("wallet", "http://localhost:3301", "BRC-100 wallet wire endpoint")

	flag.Parse()

	if err := run(*target, *walletURL); err != nil {
		slog.Error("request failed", "error", err)
		os.Exit(1)
	}
}

// run fetches target once and copies the response body to stdout.
func run(target, walletURL string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	client, err := pay402.NewClient(pay402.ClientOptions{
		Wallet: &substrates.WalletWireTransceiver{Wire: substrates.NewHTTPWalletWire("", walletURL, nil)},
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}

	res, err := client.Do(req)
	if err != nil {
		return err
	}

	defer func() { _ = res.Body.Close() }()

	slog.Info("response", "status", res.Status)

	_, err = io.Copy(os.Stdout, res.Body)

	return err
}
