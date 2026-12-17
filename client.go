package pay402

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/script"
	"github.com/bsv-blockchain/go-sdk/transaction/template/p2pkh"
	"github.com/bsv-blockchain/go-sdk/wallet"
)

// ClientOptions configures a Client.
type ClientOptions struct {
	// Wallet is the client wallet that funds payments. Required.
	Wallet wallet.Interface
	// HTTPClient sends the requests. Defaults to http.DefaultClient.
	HTTPClient *http.Client
	// CacheTimeout is how long a paid GET response is served from cache.
	// Zero uses DefaultCacheTimeout; a negative value disables caching.
	CacheTimeout time.Duration
}

// Client is an HTTP client that pays BRC-121 402 challenges automatically.
//
// A Client is safe for concurrent use.
type Client struct {
	wallet       wallet.Interface
	httpClient   *http.Client
	cacheTimeout time.Duration
	now          func() time.Time
	entropy      io.Reader

	mu    sync.Mutex
	cache map[string]*cacheEntry
}

// cacheEntry is a fully buffered paid response.
type cacheEntry struct {
	status     string
	statusCode int
	proto      string
	protoMajor int
	protoMinor int
	header     http.Header
	body       []byte
	expires    time.Time
}

// paymentTarget is the wallet originator and description path for a payment URL.
type paymentTarget struct {
	origin string
	path   string
}

// customInstructions travel with the payment output so the payer's wallet can
// later prove or recover the payment; the field names match @bsv/402-pay.
type customInstructions struct {
	DerivationPrefix  string `json:"derivationPrefix"`
	DerivationSuffix  string `json:"derivationSuffix"`
	ServerIdentityKey string `json:"serverIdentityKey"`
}

// NewClient returns a Client configured by opts.
//
// Parameters:
// - opts: the wallet plus optional HTTP client and cache timeout
//
// Returns:
// - *Client: the configured client
// - error: ErrNilWallet when opts.Wallet is nil
func NewClient(opts ClientOptions) (*Client, error) {
	if opts.Wallet == nil {
		return nil, ErrNilWallet
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	cacheTimeout := opts.CacheTimeout
	if cacheTimeout == 0 {
		cacheTimeout = DefaultCacheTimeout
	}

	return &Client{
		wallet:       opts.Wallet,
		httpClient:   httpClient,
		cacheTimeout: cacheTimeout,
		now:          time.Now,
		entropy:      rand.Reader,
		cache:        make(map[string]*cacheEntry),
	}, nil
}

// Do sends req and pays a BRC-121 challenge if the server asks for one.
//
// This function performs the following steps:
// - Serves a GET from cache when a fresh paid response exists
// - Sends the request; anything but a 402 carrying x-bsv-sats and x-bsv-server is returned as is
// - Builds a payment with ConstructPaymentHeaders and resends the request with it
// - Caches a successful (2xx) paid GET response and returns a buffered copy
//
// Parameters:
// - req: the request; its context controls cancellation of HTTP and wallet calls
//
// Returns:
// - *http.Response: the server's response, or a cached copy; the caller must close its Body
// - error: transport errors, or a wrapped payment construction error
//
// Side Effects:
// - Creates a payment transaction with the client wallet when challenged.
//
// Notes:
// - A request body without GetBody is buffered in memory so it can be resent.
// - Cached GET responses are keyed by URL only; request headers are not part of the key.
// - A second 402 after paying is returned to the caller rather than paid again.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	key := cacheKey(req)
	if res, ok := c.lookup(key, req); ok {
		return res, nil
	}

	req, err := replayable(req)
	if err != nil {
		return nil, err
	}

	res, err := c.httpClient.Do(req) //nolint:gosec // G704: the caller chooses the URL; Do only adds payment headers
	if err != nil {
		return nil, err
	}

	sats, serverKey, ok := challengeOf(res)
	if !ok {
		return res, nil
	}

	drain(res.Body)

	return c.pay(req, key, sats, serverKey)
}

// ClearCache evicts every cached response.
func (c *Client) ClearCache() {
	c.mu.Lock()
	defer c.mu.Unlock()

	clear(c.cache)
}

// pay answers a challenge: build the payment, resend the request, cache the result.
func (c *Client) pay(req *http.Request, key string, sats uint64, serverKey string) (*http.Response, error) {
	headers, err := constructPaymentHeaders(
		req.Context(), c.wallet, req.URL.String(), sats, serverKey, c.now(), c.entropy,
	)
	if err != nil {
		return nil, err
	}

	paid, err := paidRequest(req, headers)
	if err != nil {
		return nil, err
	}

	res, err := c.httpClient.Do(paid) //nolint:gosec // G704: resends the caller's own request with payment headers
	if err != nil {
		return nil, err
	}

	if key == "" || res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return res, nil
	}

	return c.store(key, res)
}

// lookup returns a fresh cached response for key, dropping it if expired.
func (c *Client) lookup(key string, req *http.Request) (*http.Response, bool) {
	if key == "" {
		return nil, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.cache[key]
	if !ok {
		return nil, false
	}

	if !c.now().Before(entry.expires) {
		delete(c.cache, key)

		return nil, false
	}

	return entry.response(req), true
}

// store buffers res, caches it under key and returns a replayable copy.
func (c *Client) store(key string, res *http.Response) (*http.Response, error) {
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()

	if err != nil {
		return nil, fmt.Errorf("pay402: read paid response: %w", err)
	}

	now := c.now()
	entry := &cacheEntry{
		status:     res.Status,
		statusCode: res.StatusCode,
		proto:      res.Proto,
		protoMajor: res.ProtoMajor,
		protoMinor: res.ProtoMinor,
		header:     res.Header.Clone(),
		body:       body,
		expires:    now.Add(c.cacheTimeout),
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for k, e := range c.cache {
		if !now.Before(e.expires) {
			delete(c.cache, k)
		}
	}

	c.cache[key] = entry

	return entry.response(res.Request), nil
}

// response materializes the entry as a new *http.Response with its own body reader.
func (e *cacheEntry) response(req *http.Request) *http.Response {
	return &http.Response{
		Status:        e.status,
		StatusCode:    e.statusCode,
		Proto:         e.proto,
		ProtoMajor:    e.protoMajor,
		ProtoMinor:    e.protoMinor,
		Header:        e.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(e.body)),
		ContentLength: int64(len(e.body)),
		Request:       req,
	}
}

// ConstructPaymentHeaders builds the BRC-121 payment headers for a payment of
// sats satoshis to the server at rawURL, without sending any request.
//
// This function performs the following steps:
// - Generates an 8-byte random nonce (derivation prefix) and a millisecond timestamp
// - Derives the server's BRC-29 payment key with the wallet (BRC-42, counterparty = server)
// - Creates a payment action with one P2PKH output at index 0
// - Returns the BEEF, sender key, nonce, timestamp and output index as headers
//
// Parameters:
// - ctx: controls cancellation of the wallet calls
// - w: the client wallet that funds the payment
// - rawURL: the absolute URL being paid for; its origin is the wallet originator
// - sats: the amount from the server's x-bsv-sats header; must be > 0
// - serverIdentityKey: the server's x-bsv-server header (DER hex)
//
// Returns:
// - PaymentHeaders: the headers to attach to the retried request
// - error: ErrNilWallet, ErrZeroAmount, ErrInvalidURL, ErrInvalidServerKey,
// ErrEmptyWalletResult or a wrapped wallet error
//
// Side Effects:
// - Creates (and, depending on the wallet, broadcasts) a payment transaction.
//
// Notes:
// - Use this for custom transports; Client.Do calls it for you.
func ConstructPaymentHeaders(
	ctx context.Context,
	w wallet.Interface,
	rawURL string,
	sats uint64,
	serverIdentityKey string,
) (PaymentHeaders, error) {
	return constructPaymentHeaders(ctx, w, rawURL, sats, serverIdentityKey, time.Now(), rand.Reader)
}

// constructPaymentHeaders is ConstructPaymentHeaders with an explicit clock and entropy source.
func constructPaymentHeaders(
	ctx context.Context,
	w wallet.Interface,
	rawURL string,
	sats uint64,
	serverIdentityKey string,
	now time.Time,
	entropy io.Reader,
) (PaymentHeaders, error) {
	target, server, err := checkPaymentRequest(w, rawURL, sats, serverIdentityKey)
	if err != nil {
		return PaymentHeaders{}, err
	}

	nonce, err := newNonce(entropy)
	if err != nil {
		return PaymentHeaders{}, err
	}

	timestamp := strconv.FormatInt(now.UnixMilli(), 10)
	instructions := customInstructions{
		DerivationPrefix:  nonce,
		DerivationSuffix:  base64.StdEncoding.EncodeToString([]byte(timestamp)),
		ServerIdentityKey: serverIdentityKey,
	}

	lockingScript, err := paymentLockingScript(ctx, w, target.origin, server, instructions)
	if err != nil {
		return PaymentHeaders{}, err
	}

	sender, err := senderIdentityKey(ctx, w, target.origin)
	if err != nil {
		return PaymentHeaders{}, err
	}

	beef, err := createPayment(ctx, w, target, sats, lockingScript, instructions)
	if err != nil {
		return PaymentHeaders{}, err
	}

	return PaymentHeaders{
		Sender: sender,
		BEEF:   base64.StdEncoding.EncodeToString(beef),
		Nonce:  nonce,
		Time:   timestamp,
		Vout:   "0",
	}, nil
}

// checkPaymentRequest validates the inputs that need no wallet call.
func checkPaymentRequest(
	w wallet.Interface, rawURL string, sats uint64, serverIdentityKey string,
) (paymentTarget, *ec.PublicKey, error) {
	if w == nil {
		return paymentTarget{}, nil, ErrNilWallet
	}

	if sats == 0 {
		return paymentTarget{}, nil, ErrZeroAmount
	}

	target, err := parseTarget(rawURL)
	if err != nil {
		return paymentTarget{}, nil, err
	}

	server, err := ec.PublicKeyFromString(serverIdentityKey)
	if err != nil {
		return paymentTarget{}, nil, fmt.Errorf("%w: %w", ErrInvalidServerKey, err)
	}

	return target, server, nil
}

// newNonce reads nonceSize random bytes and returns them base64-encoded.
func newNonce(entropy io.Reader) (string, error) {
	buf := make([]byte, nonceSize)
	if _, err := io.ReadFull(entropy, buf); err != nil {
		return "", fmt.Errorf("pay402: generate nonce: %w", err)
	}

	return base64.StdEncoding.EncodeToString(buf), nil
}

// paymentLockingScript derives the server's one-time payment key and returns
// a P2PKH locking script paying it.
func paymentLockingScript(
	ctx context.Context, w wallet.Interface, origin string, server *ec.PublicKey, in customInstructions,
) ([]byte, error) {
	res, err := w.GetPublicKey(ctx, wallet.GetPublicKeyArgs{
		EncryptionArgs: wallet.EncryptionArgs{
			ProtocolID:   BRC29Protocol(),
			KeyID:        in.DerivationPrefix + " " + in.DerivationSuffix,
			Counterparty: wallet.Counterparty{Type: wallet.CounterpartyTypeOther, Counterparty: server},
		},
	}, origin)
	if err != nil {
		return nil, fmt.Errorf("pay402: derive payment key: %w", err)
	}

	if res == nil || res.PublicKey == nil {
		return nil, fmt.Errorf("pay402: derive payment key: %w", ErrEmptyWalletResult)
	}

	// The network flag only affects the address string; the script uses the key hash.
	address, err := script.NewAddressFromPublicKey(res.PublicKey, true)
	if err != nil {
		return nil, fmt.Errorf("pay402: payment address: %w", err)
	}

	lock, err := p2pkh.Lock(address)
	if err != nil {
		return nil, fmt.Errorf("pay402: payment locking script: %w", err)
	}

	return lock.Bytes(), nil
}

// senderIdentityKey returns the client wallet's identity key (DER hex).
func senderIdentityKey(ctx context.Context, w wallet.Interface, origin string) (string, error) {
	res, err := w.GetPublicKey(ctx, wallet.GetPublicKeyArgs{IdentityKey: true}, origin)
	if err != nil {
		return "", fmt.Errorf("pay402: get sender identity key: %w", err)
	}

	if res == nil || res.PublicKey == nil {
		return "", fmt.Errorf("pay402: get sender identity key: %w", ErrEmptyWalletResult)
	}

	return res.PublicKey.ToDERHex(), nil
}

// createPayment asks the wallet for a transaction with the payment as output 0.
// Output randomization is disabled because the protocol sends x-bsv-vout: 0.
func createPayment(
	ctx context.Context,
	w wallet.Interface,
	target paymentTarget,
	sats uint64,
	lockingScript []byte,
	in customInstructions,
) ([]byte, error) {
	encoded, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("pay402: encode custom instructions: %w", err)
	}

	randomize := false

	res, err := w.CreateAction(ctx, wallet.CreateActionArgs{
		Description: "Paid Content: " + target.path,
		Outputs: []wallet.CreateActionOutput{{
			Satoshis:           sats,
			LockingScript:      lockingScript,
			OutputDescription:  PaymentOutputDescription,
			CustomInstructions: string(encoded),
			Tags:               []string{PaymentLabel},
		}},
		Labels:  []string{PaymentLabel},
		Options: &wallet.CreateActionOptions{RandomizeOutputs: &randomize},
	}, target.origin)
	if err != nil {
		return nil, fmt.Errorf("pay402: create payment action: %w", err)
	}

	if res == nil || len(res.Tx) == 0 {
		return nil, fmt.Errorf("pay402: create payment action: %w", ErrEmptyWalletResult)
	}

	return res.Tx, nil
}

// parseTarget returns the origin (scheme://host[:port], as a browser computes
// it) and path of an absolute URL. A scheme-relative URL defaults to https.
func parseTarget(rawURL string) (paymentTarget, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return paymentTarget{}, fmt.Errorf("%w: %w", ErrInvalidURL, err)
	}

	if u.Hostname() == "" {
		return paymentTarget{}, fmt.Errorf("%w: %q has no host", ErrInvalidURL, rawURL)
	}

	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}

	return paymentTarget{origin: originOf(u), path: path}, nil
}

// originOf lowercases the scheme and host and drops the scheme's default port.
func originOf(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	if scheme == "" {
		scheme = "https"
	}

	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}

	switch {
	case port != "":
		host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		host = "[" + host + "]"
	}

	return scheme + "://" + host
}

// cacheKey returns the cache key for a cacheable (GET) request, or "".
func cacheKey(req *http.Request) string {
	if req.Method != "" && req.Method != http.MethodGet {
		return ""
	}

	return http.MethodGet + " " + req.URL.String()
}

// replayable returns req, or a clone with a buffered body, so the body can be
// sent twice. Requests built from bytes or strings already carry GetBody.
func replayable(req *http.Request) (*http.Request, error) {
	if req.Body == nil || req.Body == http.NoBody || req.GetBody != nil {
		return req, nil
	}

	buf, err := io.ReadAll(req.Body)
	_ = req.Body.Close()

	if err != nil {
		return nil, fmt.Errorf("pay402: buffer request body: %w", err)
	}

	clone := req.Clone(req.Context())
	clone.Body = io.NopCloser(bytes.NewReader(buf))
	clone.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(buf)), nil
	}
	clone.ContentLength = int64(len(buf))

	return clone, nil
}

// paidRequest clones req with a fresh body and the payment headers.
func paidRequest(req *http.Request, h PaymentHeaders) (*http.Request, error) {
	paid := req.Clone(req.Context())

	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, fmt.Errorf("pay402: replay request body: %w", err)
		}

		paid.Body = body
	}

	h.Apply(paid.Header)

	return paid, nil
}

// challengeOf extracts a BRC-121 challenge from a 402 response.
func challengeOf(res *http.Response) (uint64, string, bool) {
	if res.StatusCode != http.StatusPaymentRequired {
		return 0, "", false
	}

	serverKey := res.Header.Get(HeaderServer)
	sats, err := strconv.ParseUint(res.Header.Get(HeaderSats), 10, 64)

	if err != nil || sats == 0 || serverKey == "" {
		return 0, "", false
	}

	return sats, serverKey, true
}

// drain discards the rest of body and closes it so the connection can be reused.
func drain(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainBytes))
	_ = body.Close()
}
