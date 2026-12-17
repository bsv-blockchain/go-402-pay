package pay402_test

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
	"github.com/bsv-blockchain/go-402-pay/internal/paytest"
)

// FuzzValidatePayment feeds arbitrary header values to the validator: it must
// never panic, and must return exactly one of a result or an error.
func FuzzValidatePayment(f *testing.F) {
	valid := paytest.Payment(f, 100, fixedNow())

	f.Add(valid.Sender, valid.BEEF, valid.Nonce, valid.Time, valid.Vout)
	f.Add("", "", "", "", "")
	f.Add(valid.Sender, "AAAA", valid.Nonce, valid.Time, "0")
	f.Add(valid.Sender, base64.StdEncoding.EncodeToString([]byte{0x01, 0x01, 0x01, 0x01}), valid.Nonce, valid.Time, "0")
	f.Add("02", valid.BEEF, "!!", "-9223372036854775808", "4294967295")
	f.Add(valid.Sender, valid.BEEF, valid.Nonce, valid.Time, "18446744073709551616")

	f.Fuzz(func(t *testing.T, sender, beef, nonce, ts, vout string) {
		h := pay402.PaymentHeaders{Sender: sender, BEEF: beef, Nonce: nonce, Time: ts, Vout: vout}

		result, err := pay402.ValidatePaymentAt(t.Context(), paytest.AcceptingWallet(t), h, "/", 100, 0, fixedNow())
		if err != nil {
			assert.Nil(t, result)

			return
		}

		require.NotNil(t, result)
		assert.GreaterOrEqual(t, result.SatoshisPaid, uint64(100))
		assert.Equal(t, sender, result.SenderIdentityKey)
	})
}
