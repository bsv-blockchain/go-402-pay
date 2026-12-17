package pay402_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/wallet"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// exampleWallet returns an in-memory wallet that can report its identity key.
// Production code uses a full BRC-100 wallet that can also create and
// internalize actions.
func exampleWallet() wallet.Interface {
	key, err := ec.NewPrivateKey()
	if err != nil {
		panic(err)
	}

	w, err := wallet.NewCompletedProtoWallet(key)
	if err != nil {
		panic(err)
	}

	return w
}

// ExampleNewPaywall protects a mux: /article costs 100 sats, everything else is free.
func ExampleNewPaywall() {
	mux := http.NewServeMux()
	mux.HandleFunc("/article", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "the article")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "home")
	})

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: exampleWallet(),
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

	handler := pw.Middleware(mux)

	for _, path := range []string{"/", "/article"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
		fmt.Println(path, rec.Code, rec.Header().Get(pay402.HeaderSats), rec.Body.String())
	}

	// Output:
	// / 200  home
	// /article 402 100
}

// ExamplePaywall_Evaluate shows the decision an adapter acts on.
func ExamplePaywall_Evaluate() {
	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet:         exampleWallet(),
		CalculatePrice: func(string) uint64 { return 250 },
	})
	if err != nil {
		fmt.Println(err)

		return
	}

	d := pw.Evaluate(context.Background(), "/report", pay402.PaymentHeaders{})

	switch d.Outcome {
	case pay402.OutcomePaymentRequired:
		fmt.Println(d.Outcome, d.Price, d.IdentityKey != "")
	case pay402.OutcomeFree, pay402.OutcomePaid, pay402.OutcomeError:
		fmt.Println("unexpected", d.Outcome)
	}

	// Output:
	// payment-required 250 true
}

// ExamplePaymentFromContext reads the accepted payment inside a handler.
func ExamplePaymentFromContext() {
	handler := func(w http.ResponseWriter, r *http.Request) {
		payment, ok := pay402.PaymentFromContext(r.Context())
		if !ok {
			_, _ = io.WriteString(w, "free")

			return
		}

		_, _ = fmt.Fprintf(w, "paid %d of %d sats in %s", payment.SatoshisPaid, payment.Price, payment.TXID)
	}

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	req = req.WithContext(pay402.NewContext(req.Context(), &pay402.PaymentResult{
		SatoshisPaid: 120, Price: 100, TXID: "abc123",
	}))

	rec := httptest.NewRecorder()
	handler(rec, req)
	fmt.Println(rec.Body.String())

	// Output:
	// paid 120 of 100 sats in abc123
}

// ExampleSend402 writes a payment challenge by hand.
func ExampleSend402() {
	rec := httptest.NewRecorder()

	pay402.Send402(rec, "02...server-identity-key", 500)

	fmt.Println(rec.Code, rec.Header().Get(pay402.HeaderSats), rec.Header().Get(pay402.HeaderServer))

	// Output:
	// 402 500 02...server-identity-key
}

// ExampleHeadersFromRequest reads the payment headers from a request.
func ExampleHeadersFromRequest() {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	req.Header.Set(pay402.HeaderTime, "1750000000000")
	req.Header.Set(pay402.HeaderVout, "0")

	h := pay402.HeadersFromRequest(req)

	fmt.Println(h.Time, h.Vout, h.Complete())

	// Output:
	// 1750000000000 0 false
}

// ExampleChallengeHeaderNames configures CORS for cross-origin browser clients.
// The CORS layer wraps the paywall, so it answers the preflight request (which
// never carries a payment) before the paywall prices it. Use a CORS library
// that checks the Origin in production; this hand-written layer only shows
// which headers to allow and expose.
func ExampleChallengeHeaderNames() {
	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet:         exampleWallet(),
		CalculatePrice: func(string) uint64 { return 100 },
	})
	if err != nil {
		fmt.Println(err)

		return
	}

	allow := strings.Join(pay402.PaymentHeaderNames(), ", ")
	expose := strings.Join(pay402.ChallengeHeaderNames(), ", ")

	cors := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example")
			w.Header().Set("Access-Control-Expose-Headers", expose)

			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Allow-Headers", allow)
				w.WriteHeader(http.StatusNoContent)

				return
			}

			next.ServeHTTP(w, r)
		})
	}

	handler := cors(pw.Middleware(http.NotFoundHandler()))

	for _, method := range []string{http.MethodOptions, http.MethodGet} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, "/article", nil))
		fmt.Println(method, rec.Code, rec.Header().Get("Access-Control-Expose-Headers"))
	}

	fmt.Println("allow:", allow)

	// Output:
	// OPTIONS 204 x-bsv-sats, x-bsv-server
	// GET 402 x-bsv-sats, x-bsv-server
	// allow: x-bsv-sender, x-bsv-beef, x-bsv-nonce, x-bsv-time, x-bsv-vout
}

// ExampleBRC29Protocol shows the key derivation protocol used for payments.
func ExampleBRC29Protocol() {
	p := pay402.BRC29Protocol()

	fmt.Println(p.SecurityLevel, p.Protocol)

	// Output:
	// 2 3241645161d8
}

// ExampleNewClient pays for content automatically. The wallet must be able to
// create actions (for example a BRC-100 wallet client).
func ExampleNewClient() {
	var clientWallet wallet.Interface // your BRC-100 wallet

	client, err := pay402.NewClient(pay402.ClientOptions{Wallet: clientWallet})
	if err != nil {
		fmt.Println(err)

		return
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
		"https://example.com/api/summarize", strings.NewReader(`{"text":"..."}`))
	if err != nil {
		fmt.Println(err)

		return
	}

	res, err := client.Do(req)
	if err != nil {
		fmt.Println(err)

		return
	}

	defer func() { _ = res.Body.Close() }()

	fmt.Println(res.Status)
}

// ExampleConstructPaymentHeaders attaches a payment to a request manually.
func ExampleConstructPaymentHeaders() {
	var clientWallet wallet.Interface // your BRC-100 wallet

	ctx := context.Background()
	url := "https://example.com/article"

	// sats and serverKey come from a 402 response's x-bsv-sats and x-bsv-server headers.
	h, err := pay402.ConstructPaymentHeaders(ctx, clientWallet, url, 100, "02...server-identity-key")
	if err != nil {
		fmt.Println(err)

		return
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		fmt.Println(err)

		return
	}

	h.Apply(req.Header)
}
