package pay402_test

import (
	"strings"
	"testing"

	"github.com/bsv-blockchain/go-sdk/wallet"
	"github.com/stretchr/testify/assert"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// TestHeaderNamesShareProtocolPrefix verifies every header is a lowercase x-bsv-* name (wire compatibility).
func TestHeaderNamesShareProtocolPrefix(t *testing.T) {
	t.Parallel()

	headers := []string{
		pay402.HeaderSats, pay402.HeaderServer, pay402.HeaderBeef, pay402.HeaderSender,
		pay402.HeaderNonce, pay402.HeaderTime, pay402.HeaderVout,
	}

	for _, h := range headers {
		assert.True(t, strings.HasPrefix(h, pay402.HeaderPrefix), h)
		assert.Equal(t, strings.ToLower(h), h)
	}
}

// TestBRC29ProtocolMatchesSpecification verifies the BRC-29 protocol identifier.
func TestBRC29ProtocolMatchesSpecification(t *testing.T) {
	t.Parallel()

	p := pay402.BRC29Protocol()

	assert.Equal(t, wallet.SecurityLevelEveryAppAndCounterparty, p.SecurityLevel)
	assert.Equal(t, "3241645161d8", p.Protocol)
}

// TestBRC29ProtocolReturnsIndependentCopies verifies callers cannot mutate shared state.
func TestBRC29ProtocolReturnsIndependentCopies(t *testing.T) {
	t.Parallel()

	p := pay402.BRC29Protocol()
	p.Protocol = "mutated"

	assert.Equal(t, "3241645161d8", pay402.BRC29Protocol().Protocol)
}
