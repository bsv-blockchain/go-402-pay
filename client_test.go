package pay402_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bsv-blockchain/go-sdk/transaction"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// errBroken simulates a failing reader or transport.
var errBroken = errors.New("broken")

// roundTripFunc adapts a function to http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper.
func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// errReader fails every read.
type errReader struct{}

// Read implements io.Reader.
func (errReader) Read([]byte) (int, error) { return 0, errBroken }

// paidServer is an httptest server behind a real Paywall with a verifying receiving wallet.
type paidServer struct {
	*httptest.Server

	hits     atomic.Int32
	payments atomic.Int32
}

// newPaidServer prices every path at price; the handler echoes the method, body and payment.
func newPaidServer(t *testing.T, price uint64) *paidServer {
	t.Helper()

	pw, err := pay402.NewPaywall(pay402.Options{
		Wallet: paytest.ReceivingWallet(t), CalculatePrice: flatPrice(price), Logger: discardLogger(),
	})
	require.NoError(t, err)

	s := &paidServer{}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		if p, ok := pay402.PaymentFromContext(r.Context()); ok {
			s.payments.Add(1)
			w.Header().Set("X-Txid", p.TXID)
		}

		_, _ = io.WriteString(w, r.Method+" "+string(body)) //nolint:gosec // G705: test server echoes its own test input
	})
	counted := pw.Middleware(inner)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		counted.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)

	return s
}

// newClient builds a Client for w with the given cache timeout.
func newClient(t *testing.T, w wallet.Interface, httpClient *http.Client, cache time.Duration) *pay402.Client {
	t.Helper()

	c, err := pay402.NewClient(pay402.ClientOptions{Wallet: w, HTTPClient: httpClient, CacheTimeout: cache})
	require.NoError(t, err)

	return c
}

// readBody reads and closes a response body.
func readBody(t *testing.T, res *http.Response) string {
	t.Helper()

	defer func() { _ = res.Body.Close() }()

	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	return string(body)
}

// fetched is a response with its body already read and closed.
type fetched struct {
	status     int
	statusText string
	header     http.Header
	body       string
}

// do sends req through c and returns the consumed response.
func do(t *testing.T, c *pay402.Client, req *http.Request) fetched {
	t.Helper()

	res, err := c.Do(req)
	require.NoError(t, err)

	defer func() { _ = res.Body.Close() }()

	return fetched{status: res.StatusCode, statusText: res.Status, header: res.Header, body: readBody(t, res)}
}

// get sends a GET through c and returns the consumed response.
func get(t *testing.T, c *pay402.Client, url string) fetched {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)

	return do(t, c, req)
}

// TestNewClientRequiresWallet verifies the wallet option is mandatory.
func TestNewClientRequiresWallet(t *testing.T) {
	t.Parallel()

	c, err := pay402.NewClient(pay402.ClientOptions{})

	require.ErrorIs(t, err, pay402.ErrNilWallet)
	assert.Nil(t, c)
}

// TestNewClientDefaultsToDefaultHTTPClient verifies a nil HTTPClient still sends requests.
func TestNewClientDefaultsToDefaultHTTPClient(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 0)

	c, err := pay402.NewClient(pay402.ClientOptions{Wallet: paytest.Wallet(t)})
	require.NoError(t, err)

	assert.Equal(t, "GET ", get(t, c, srv.URL).body)
}

// TestClientDoPaysChallenge verifies a GET is paid once and served.
func TestClientDoPaysChallenge(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)
	c := newClient(t, paytest.PayingWallet(t), srv.Client(), 0)

	res := get(t, c, srv.URL+"/article")

	assert.Equal(t, http.StatusOK, res.status)
	assert.Equal(t, "200 OK", res.statusText)
	assert.Equal(t, "GET ", res.body)
	assert.NotEmpty(t, res.header.Get("X-Txid"))
	assert.Equal(t, int32(2), srv.hits.Load())
	assert.Equal(t, int32(1), srv.payments.Load())
}

// TestClientDoPassesThroughNon402 verifies ordinary responses are returned untouched.
func TestClientDoPassesThroughNon402(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 0)
	w := paytest.Wallet(t)
	w.OnCreateAction().ReturnError(errBroken)

	res := get(t, newClient(t, w, srv.Client(), 0), srv.URL)

	assert.Equal(t, http.StatusOK, res.status)
	assert.Equal(t, "GET ", res.body)
	assert.Equal(t, int32(1), srv.hits.Load())
}

// TestClientDoReturnsUnpayableChallenge verifies a 402 that is not a valid BRC-121 challenge is returned as is.
func TestClientDoReturnsUnpayableChallenge(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		sats   string
		server string
	}{
		{name: "no headers"},
		{name: "missing sats", server: "key"},
		{name: "missing server", sats: "100"},
		{name: "zero sats", sats: "0", server: "key"},
		{name: "non-numeric sats", sats: "lots", server: "key"},
		{name: "negative sats", sats: "-5", server: "key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.sats != "" {
					w.Header().Set(pay402.HeaderSats, tt.sats)
				}

				if tt.server != "" {
					w.Header().Set(pay402.HeaderServer, tt.server)
				}

				w.WriteHeader(http.StatusPaymentRequired)
				_, _ = io.WriteString(w, "pay up")
			}))
			t.Cleanup(srv.Close)

			res := get(t, newClient(t, paytest.Wallet(t), srv.Client(), 0), srv.URL)

			assert.Equal(t, http.StatusPaymentRequired, res.status)
			assert.Equal(t, "pay up", res.body)
		})
	}
}

// TestClientDoReplaysRequestBody verifies the paid retry resends the original body.
func TestClientDoReplaysRequestBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body func() io.Reader
	}{
		{name: "body with GetBody", body: func() io.Reader { return strings.NewReader("hello") }},
		{name: "body without GetBody", body: func() io.Reader { return io.NopCloser(strings.NewReader("hello")) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newPaidServer(t, 100)
			c := newClient(t, paytest.PayingWallet(t), srv.Client(), 0)

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/submit", tt.body())
			require.NoError(t, err)

			res, err := c.Do(req)
			require.NoError(t, err)

			defer func() { _ = res.Body.Close() }()

			assert.Equal(t, http.StatusOK, res.StatusCode)
			assert.Equal(t, "POST hello", readBody(t, res))
			assert.Empty(t, req.Header.Get(pay402.HeaderBeef), "caller's request must not be mutated")
		})
	}
}

// TestClientDoCachesPaidGET verifies a second GET is served from cache without paying.
func TestClientDoCachesPaidGET(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)
	c := newClient(t, paytest.PayingWallet(t), srv.Client(), 0)

	first := get(t, c, srv.URL+"/article").body

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/article", nil)
	require.NoError(t, err)

	cached, err := c.Do(req)
	require.NoError(t, err)

	defer func() { _ = cached.Body.Close() }()

	assert.Same(t, req, cached.Request)
	assert.Equal(t, int64(len(first)), cached.ContentLength)
	assert.Equal(t, "HTTP/1.1", cached.Proto)
	assert.Equal(t, first, readBody(t, cached))
	assert.Equal(t, int32(2), srv.hits.Load(), "cache hit must not reach the server")
	assert.Equal(t, int32(1), srv.payments.Load())
}

// TestClientDoDoesNotCacheNonGET verifies only GET responses are cached.
func TestClientDoDoesNotCacheNonGET(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)
	c := newClient(t, paytest.PayingWallet(t), srv.Client(), 0)

	for range 2 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL+"/item", strings.NewReader("x"))
		require.NoError(t, err)

		assert.Equal(t, "PUT x", do(t, c, req).body)
	}

	assert.Equal(t, int32(2), srv.payments.Load())
	assert.Equal(t, 0, c.CacheLen())
}

// TestClientDoCacheExpires verifies an expired entry is paid for again and purged.
func TestClientDoCacheExpires(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)
	// The client clock also stamps payments, so the advance stays inside the server's payment window.
	c := newClient(t, paytest.PayingWallet(t), srv.Client(), 10*time.Second)

	now := time.Now()

	c.SetClock(func() time.Time { return now })

	get(t, c, srv.URL+"/a")
	get(t, c, srv.URL+"/b")
	require.Equal(t, 2, c.CacheLen())

	now = now.Add(10 * time.Second)

	get(t, c, srv.URL+"/a")

	assert.Equal(t, int32(3), srv.payments.Load())
	assert.Equal(t, 1, c.CacheLen(), "storing /a again must purge the expired /b entry")
}

// TestClientDoCacheDisabled verifies a negative CacheTimeout pays every time.
func TestClientDoCacheDisabled(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)
	c := newClient(t, paytest.PayingWallet(t), srv.Client(), -1)

	get(t, c, srv.URL)
	get(t, c, srv.URL)

	assert.Equal(t, int32(2), srv.payments.Load())
}

// TestClientClearCache verifies ClearCache forces the next GET to pay.
func TestClientClearCache(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)
	c := newClient(t, paytest.PayingWallet(t), srv.Client(), 0)

	get(t, c, srv.URL)
	c.ClearCache()
	assert.Equal(t, 0, c.CacheLen())

	get(t, c, srv.URL)
	assert.Equal(t, int32(2), srv.payments.Load())
}

// TestClientDoReturnsSecondChallenge verifies a 402 after paying is returned, not paid again or cached.
func TestClientDoReturnsSecondChallenge(t *testing.T) {
	t.Parallel()

	serverKey := paytest.IdentityKey(t, paytest.Wallet(t))

	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		pay402.Send402(w, serverKey, 100)
	}))
	t.Cleanup(srv.Close)

	c := newClient(t, paytest.PayingWallet(t), srv.Client(), 0)
	res := get(t, c, srv.URL)

	assert.Equal(t, http.StatusPaymentRequired, res.status)
	assert.Equal(t, int32(2), hits.Load())
	assert.Equal(t, 0, c.CacheLen())
}

// challengeResponse returns a valid 402 challenge for serverKey.
func challengeResponse(serverKey string) *http.Response {
	h := http.Header{}
	h.Set(pay402.HeaderSats, "100")
	h.Set(pay402.HeaderServer, serverKey)

	return &http.Response{StatusCode: http.StatusPaymentRequired, Header: h, Body: http.NoBody}
}

// scriptedClient returns an HTTP client whose nth round trip (1-based) is answered by respond.
// Request bodies are consumed first, as a real transport would.
func scriptedClient(respond func(n int32) (*http.Response, error)) *http.Client {
	var calls atomic.Int32

	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			if _, err := io.ReadAll(r.Body); err != nil {
				return nil, err
			}
		}

		return respond(calls.Add(1))
	})}
}

// responder answers the nth (1-based) round trip of a scripted transport.
type responder func(serverKey string, n int32) (*http.Response, error)

// clientErrorCase is one failure scenario for Client.Do.
type clientErrorCase struct {
	name    string
	respond responder
	wallet  func(*testing.T) wallet.Interface
	request func(*testing.T) *http.Request
	entropy io.Reader
}

// run executes the scenario and requires Do to fail with errBroken.
func (tc clientErrorCase) run(t *testing.T, serverKey string) {
	t.Helper()

	respond := tc.respond
	if respond == nil {
		respond = func(key string, _ int32) (*http.Response, error) { return challengeResponse(key), nil }
	}

	w := tc.wallet(t)
	c := newClient(t, w, scriptedClient(func(n int32) (*http.Response, error) { return respond(serverKey, n) }), 0)

	if tc.entropy != nil {
		c.SetEntropy(tc.entropy)
	}

	res, err := c.Do(tc.request(t))
	if res != nil {
		_ = res.Body.Close()
	}

	require.ErrorIs(t, err, errBroken)
	assert.Nil(t, res)
}

// newRequest builds a request to a fixed URL.
func newRequest(t *testing.T, method string, body io.Reader) *http.Request {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, "https://example.com/x", body)
	require.NoError(t, err)

	return req
}

// payingWallet adapts paytest.PayingWallet to the table field type.
func payingWallet(t *testing.T) wallet.Interface {
	return paytest.PayingWallet(t)
}

// plainGET builds a body-less GET.
func plainGET(t *testing.T) *http.Request {
	return newRequest(t, http.MethodGet, nil)
}

// challengeThen answers the first round trip with a challenge and later ones with next.
func challengeThen(next responder) responder {
	return func(serverKey string, n int32) (*http.Response, error) {
		if n == 1 {
			return challengeResponse(serverKey), nil
		}

		return next(serverKey, n)
	}
}

// TestClientDoErrors covers transport, body and payment failures.
func TestClientDoErrors(t *testing.T) {
	t.Parallel()

	serverKey := paytest.IdentityKey(t, paytest.Wallet(t))

	tests := []clientErrorCase{
		{
			name:    "first request fails",
			respond: func(string, int32) (*http.Response, error) { return nil, errBroken },
			wallet:  payingWallet, request: plainGET,
		},
		{
			name:    "paid request fails",
			respond: challengeThen(func(string, int32) (*http.Response, error) { return nil, errBroken }),
			wallet:  payingWallet, request: plainGET,
		},
		{
			name: "paid response body fails",
			respond: challengeThen(func(string, int32) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(errReader{})}, nil
			}),
			wallet: payingWallet, request: plainGET,
		},
		{
			name:   "request body unreadable",
			wallet: payingWallet,
			request: func(t *testing.T) *http.Request {
				return newRequest(t, http.MethodPost, io.NopCloser(errReader{}))
			},
		},
		{
			name:   "request body cannot be replayed",
			wallet: payingWallet,
			request: func(t *testing.T) *http.Request {
				req := newRequest(t, http.MethodPost, strings.NewReader("x"))
				req.GetBody = func() (io.ReadCloser, error) { return nil, errBroken }

				return req
			},
		},
		{
			name:    "nonce entropy fails",
			wallet:  payingWallet,
			request: plainGET,
			entropy: errReader{},
		},
		{
			name: "wallet cannot create payment",
			wallet: func(t *testing.T) wallet.Interface {
				w := paytest.Wallet(t)
				w.OnCreateAction().ReturnError(errBroken)

				return w
			},
			request: plainGET,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.run(t, serverKey)
		})
	}
}

// TestConstructPaymentHeadersBuildsPayment verifies the headers and the wallet action.
func TestConstructPaymentHeadersBuildsPayment(t *testing.T) {
	t.Parallel()

	server := paytest.Wallet(t)
	serverKey := paytest.IdentityKey(t, server)
	client := paytest.PayingWallet(t)
	entropy := bytes.Repeat([]byte{0xab}, 8)

	clientKey := paytest.IdentityKey(t, client)

	var action wallet.CreateActionArgs

	client.ExpectOriginator("https://example.com")

	inner := paytest.PayingWallet(t)

	client.OnCreateAction().Do(func(ctx context.Context, args wallet.CreateActionArgs, origin string) (*wallet.CreateActionResult, error) {
		action = args

		return inner.CreateAction(ctx, args, origin)
	})

	h, err := pay402.ConstructPaymentHeadersWith(
		t.Context(), client, "https://EXAMPLE.com:443/paid/article?id=7", 250, serverKey, fixedNow(), bytes.NewReader(entropy),
	)
	require.NoError(t, err)

	timeSuffix := base64.StdEncoding.EncodeToString([]byte(msString(fixedNow())))

	assert.Equal(t, base64.StdEncoding.EncodeToString(entropy), h.Nonce)
	assert.Equal(t, msString(fixedNow()), h.Time)
	assert.Equal(t, "0", h.Vout)
	assert.Equal(t, clientKey, h.Sender)
	assert.True(t, h.Complete())

	assert.Equal(t, "Paid Content: /paid/article", action.Description)
	assert.Equal(t, []string{pay402.PaymentLabel}, action.Labels)
	require.NotNil(t, action.Options)
	require.NotNil(t, action.Options.RandomizeOutputs)
	assert.False(t, *action.Options.RandomizeOutputs)
	require.Len(t, action.Outputs, 1)
	assert.Equal(t, uint64(250), action.Outputs[0].Satoshis)
	assert.Equal(t, pay402.PaymentOutputDescription, action.Outputs[0].OutputDescription)
	assert.Equal(t, []string{pay402.PaymentLabel}, action.Outputs[0].Tags)

	var instructions map[string]string
	require.NoError(t, json.Unmarshal([]byte(action.Outputs[0].CustomInstructions), &instructions))
	assert.Equal(t, map[string]string{
		"derivationPrefix":  h.Nonce,
		"derivationSuffix":  timeSuffix,
		"serverIdentityKey": serverKey,
	}, instructions)

	raw, err := base64.StdEncoding.DecodeString(h.BEEF)
	require.NoError(t, err)

	_, tx, _, err := transaction.ParseBeef(raw)
	require.NoError(t, err)
	assert.Equal(t, uint64(250), tx.Outputs[0].Satoshis)
	assert.Equal(t, action.Outputs[0].LockingScript, tx.Outputs[0].LockingScript.Bytes())
}

// TestConstructPaymentHeadersUsesWallClock verifies the exported function stamps the current time.
func TestConstructPaymentHeadersUsesWallClock(t *testing.T) {
	t.Parallel()

	serverKey := paytest.IdentityKey(t, paytest.Wallet(t))
	before := time.Now().UnixMilli()

	h, err := pay402.ConstructPaymentHeaders(t.Context(), paytest.PayingWallet(t), "https://example.com", 1, serverKey)
	require.NoError(t, err)

	_, err = pay402.ValidatePayment(t.Context(), paytest.AcceptingWallet(t), h, "/", 1, 0)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, h.Time, msString(time.UnixMilli(before)))
}

// splitKeyWallet is a paying wallet whose GetPublicKey returns (res, err) for
// identity lookups when identity is true, or for derived-key lookups otherwise.
func splitKeyWallet(t *testing.T, identity bool, res *wallet.GetPublicKeyResult, err error) wallet.Interface {
	t.Helper()

	w := paytest.PayingWallet(t)
	passthrough := paytest.Wallet(t)

	w.OnGetPublicKey().Do(func(ctx context.Context, args wallet.GetPublicKeyArgs, origin string) (*wallet.GetPublicKeyResult, error) {
		if args.IdentityKey == identity {
			return res, err
		}

		return passthrough.GetPublicKey(ctx, args, origin)
	})

	return w
}

// constructArgs are the ConstructPaymentHeaders inputs a test case may override.
type constructArgs struct {
	wallet wallet.Interface
	url    string
	sats   uint64
	key    string
}

// TestConstructPaymentHeadersErrors covers every failure before and during the wallet calls.
func TestConstructPaymentHeadersErrors(t *testing.T) {
	t.Parallel()

	serverKey := paytest.IdentityKey(t, paytest.Wallet(t))

	tests := []struct {
		name    string
		mutate  func(*testing.T, *constructArgs)
		wantErr error
	}{
		{
			name:    "nil wallet",
			mutate:  func(_ *testing.T, a *constructArgs) { a.wallet = nil },
			wantErr: pay402.ErrNilWallet,
		},
		{
			name:    "zero amount",
			mutate:  func(_ *testing.T, a *constructArgs) { a.sats = 0 },
			wantErr: pay402.ErrZeroAmount,
		},
		{
			name:    "url without host",
			mutate:  func(_ *testing.T, a *constructArgs) { a.url = "example.com/article" },
			wantErr: pay402.ErrInvalidURL,
		},
		{
			name:    "unparseable url",
			mutate:  func(_ *testing.T, a *constructArgs) { a.url = "http://bad host/" },
			wantErr: pay402.ErrInvalidURL,
		},
		{
			name:    "invalid server key",
			mutate:  func(_ *testing.T, a *constructArgs) { a.key = "not-a-key" },
			wantErr: pay402.ErrInvalidServerKey,
		},
		{
			name:    "derive key fails",
			mutate:  func(t *testing.T, a *constructArgs) { a.wallet = splitKeyWallet(t, false, nil, errBroken) },
			wantErr: errBroken,
		},
		{
			name:    "derive key empty",
			mutate:  func(t *testing.T, a *constructArgs) { a.wallet = splitKeyWallet(t, false, nil, nil) },
			wantErr: pay402.ErrEmptyWalletResult,
		},
		{
			name:    "sender key fails",
			mutate:  func(t *testing.T, a *constructArgs) { a.wallet = splitKeyWallet(t, true, nil, errBroken) },
			wantErr: errBroken,
		},
		{
			name: "sender key empty",
			mutate: func(t *testing.T, a *constructArgs) {
				a.wallet = splitKeyWallet(t, true, &wallet.GetPublicKeyResult{}, nil)
			},
			wantErr: pay402.ErrEmptyWalletResult,
		},
		{
			name: "create action empty",
			mutate: func(t *testing.T, a *constructArgs) {
				w := paytest.Wallet(t)
				w.OnCreateAction().ReturnSuccess(&wallet.CreateActionResult{})
				a.wallet = w
			},
			wantErr: pay402.ErrEmptyWalletResult,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := constructArgs{wallet: paytest.PayingWallet(t), url: "https://example.com/x", sats: 100, key: serverKey}
			tt.mutate(t, &args)

			h, err := pay402.ConstructPaymentHeaders(t.Context(), args.wallet, args.url, args.sats, args.key)

			require.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, pay402.PaymentHeaders{}, h)
		})
	}
}

// TestParseTarget verifies origin normalization and path extraction.
func TestParseTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		url        string
		wantOrigin string
		wantPath   string
	}{
		{name: "plain", url: "https://example.com/a", wantOrigin: "https://example.com", wantPath: "/a"},
		{name: "empty path", url: "https://example.com", wantOrigin: "https://example.com", wantPath: "/"},
		{name: "case folded", url: "HTTPS://Example.COM/A", wantOrigin: "https://example.com", wantPath: "/A"},
		{name: "query dropped", url: "https://example.com/a?b=c#d", wantOrigin: "https://example.com", wantPath: "/a"},
		{name: "default https port", url: "https://example.com:443/", wantOrigin: "https://example.com", wantPath: "/"},
		{name: "default http port", url: "http://example.com:80/", wantOrigin: "http://example.com", wantPath: "/"},
		{name: "custom port", url: "http://example.com:8080/p", wantOrigin: "http://example.com:8080", wantPath: "/p"},
		{name: "scheme relative", url: "//example.com/p", wantOrigin: "https://example.com", wantPath: "/p"},
		{name: "ipv6", url: "http://[::1]/p", wantOrigin: "http://[::1]", wantPath: "/p"},
		{name: "ipv6 with port", url: "http://[::1]:8080/p", wantOrigin: "http://[::1]:8080", wantPath: "/p"},
		{name: "escaped path", url: "https://example.com/a%20b", wantOrigin: "https://example.com", wantPath: "/a%20b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			origin, path, err := pay402.ParseTarget(tt.url)

			require.NoError(t, err)
			assert.Equal(t, tt.wantOrigin, origin)
			assert.Equal(t, tt.wantPath, path)
		})
	}
}
