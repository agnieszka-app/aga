package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// a ZUS payment recorded late in a closed month: books verify lists the
// problem and still passes, as for the other closed kinds; the amend clears it
func TestClosedPPE_VerifyAndAmend(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	_, err := runZUSPaid(t, r, "--date", "2026-09-20", "--for", "2026-09", "--social", "1000", "--labour-fund", "0", "--health", "400")
	require.NoError(t, err)
	out, err := runVerify(t, r)
	require.NoError(t, err)
	assert.Contains(t, out, "PPE 2026-09: ZUS paid in 2026-09 changed since it was closed: social 0.00 -> 1000.00 PLN, health 0.00 -> 400.00 PLN")
	assert.True(t, strings.HasSuffix(out, "✓ books verify\n"), out)

	amend := &booksPeriodAmendOptions{reason: "korekta of PPE filed"}
	s, _, _ = testStreams("")
	require.NoError(t, amend.run(ctx, r, "2026-09", s))
	out, err = runVerify(t, r)
	require.NoError(t, err)
	assert.Equal(t, "✓ books verify\n", out)
}
