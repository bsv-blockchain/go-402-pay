package pay402_test

import (
	"encoding/base64"
	"net/http"
	"testing"

	ec "github.com/bsv-blockchain/go-sdk/primitives/ec"
	"github.com/bsv-blockchain/go-sdk/transaction"
	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// TestProtocolPaymentPaysServerDerivedKey verifies BRC-29 compatibility: the
// client's payment output pays exactly the key the server derives (BRC-42,
// key ID = base64(prefix) + " " + base64(suffix), counterparty = sender).
func TestProtocolPaymentPaysServerDerivedKey(t *testing.T) {
	t.Parallel()

	serverPriv, err := ec.NewPrivateKey()
	require.NoError(t, err)

	serverKey := serverPriv.PubKey().ToDERHex()

	h, err := pay402.ConstructPaymentHeaders(t.Context(), paytest.PayingWallet(t), "https://example.com/a", 100, serverKey)
	require.NoError(t, err)

	raw, err := base64.StdEncoding.DecodeString(h.BEEF)
	require.NoError(t, err)

	_, tx, _, err := transaction.ParseBeef(raw)
	require.NoError(t, err)

	sender, err := ec.PublicKeyFromString(h.Sender)
	require.NoError(t, err)

	keyID := h.Nonce + " " + base64.StdEncoding.EncodeToString([]byte(h.Time))
	derived, err := wallet.NewKeyDeriver(serverPriv).DerivePrivateKey(pay402.BRC29Protocol(), keyID, wallet.Counterparty{
		Type: wallet.CounterpartyTypeOther, Counterparty: sender,
	})
	require.NoError(t, err)

	want, err := paytest.P2PKH(derived.PubKey())
	require.NoError(t, err)

	assert.Equal(t, want, tx.Outputs[0].LockingScript.Bytes())
}

// TestProtocolRoundTripRejectsReplay runs a client against a real paywall and
// verifies that resending the same payment headers is refused.
func TestProtocolRoundTripRejectsReplay(t *testing.T) {
	t.Parallel()

	srv := newPaidServer(t, 100)

	// Read the server key from a real challenge rather than a fixture.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/a", nil)
	require.NoError(t, err)

	challenge, err := srv.Client().Do(req)
	require.NoError(t, err)

	defer func() { _ = challenge.Body.Close() }()

	readBody(t, challenge)
	require.Equal(t, http.StatusPaymentRequired, challenge.StatusCode)
	require.Equal(t, "100", challenge.Header.Get(pay402.HeaderSats))

	serverKey := challenge.Header.Get(pay402.HeaderServer)
	h, err := pay402.ConstructPaymentHeaders(t.Context(), paytest.PayingWallet(t), srv.URL+"/a", 100, serverKey)
	require.NoError(t, err)

	send := func() int {
		paid, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/a", nil)
		require.NoError(t, reqErr)
		h.Apply(paid.Header)

		res, doErr := srv.Client().Do(paid)
		require.NoError(t, doErr)

		defer func() { _ = res.Body.Close() }()

		readBody(t, res)

		return res.StatusCode
	}

	assert.Equal(t, http.StatusOK, send())
	assert.Equal(t, http.StatusPaymentRequired, send(), "replayed payment must be rejected")
	assert.Equal(t, int32(1), srv.payments.Load())
}
