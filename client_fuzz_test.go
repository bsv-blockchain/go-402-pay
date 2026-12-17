package pay402_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pay402 "github.com/bsv-blockchain/go-402-pay"
)

// FuzzParseOriginAndPath checks URL parsing never panics and always yields a
// scheme://host origin and an absolute-looking path for accepted input.
func FuzzParseOriginAndPath(f *testing.F) {
	f.Add("https://example.com/a")
	f.Add("http://example.com:80")
	f.Add("//example.com/x?y#z")
	f.Add("http://[::1]:8080/p")
	f.Add("example.com/no-scheme")
	f.Add("http://bad host/")
	f.Add("")
	f.Add("%")

	f.Fuzz(func(t *testing.T, raw string) {
		origin, path, err := pay402.ParseTarget(raw)
		if err != nil {
			require.ErrorIs(t, err, pay402.ErrInvalidURL)

			return
		}

		assert.Contains(t, origin, "://")
		assert.NotEmpty(t, path)
		assert.False(t, strings.HasSuffix(origin, "://"), "origin must include a host: %q", origin)
	})
}
