package cmd

import (
	"context"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBooksHealthDeclared(t *testing.T) {
	// a January start with December's DRA computed settles 2025 in April
	r := newTestBooksWith(t, "--start", "2026-01", "--prev-month-zus")
	run := func(year, amount string, args ...string) (string, error) {
		o := &booksHealthDeclaredOptions{}
		parseOpts(t, o, args...)
		o.year, o.amount = year, amount
		s, out, _ := testStreams("")
		err := o.run(context.Background(), r, s)
		return out.String(), err
	}

	// January to November is one month short of the year
	before := head(t, r)
	_, err := run("2025", "8463.73")
	assert.EqualError(t, err, "health contributions declared for 2025: 8463.73 is the health contributions of 11 months of 2025, and the year has 12: give the whole year, the April DRA's block XII field 25 or the sum of all the year's DRAs")
	_, err = run("2024", "9000.00")
	assert.EqualError(t, err, "aga takes no health contributions declared for 2024: only the year before the books start takes it, 2025")
	_, err = run("2025", "-1")
	assert.ErrorContains(t, err, "amount cannot be negative")
	_, err = run("2025", "abc")
	assert.EqualError(t, err, `invalid amount "abc"`)
	assert.Equal(t, before, head(t, r), "nothing refused is committed")
	assert.False(t, r.Exists(books.HealthDeclaredPath(2025)))

	_, err = run("2025", "9233.16")
	require.NoError(t, err)
	assert.Equal(t, "books: health-declared 2025 9233.16", lastCommitMessage(t, r))
	data, err := r.ReadFile(books.HealthDeclaredPath(2025))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"amount": "9233.16"`)

	out, err := run("2025", "9233.16")
	require.NoError(t, err)
	assert.Equal(t, "the health contributions declared for 2025 are already recorded as 9233.16\n", out)
	_, err = run("2025", "9420.12")
	assert.EqualError(t, err, "the health contributions declared for 2025 are already recorded as 9233.16; to change them add --reason")

	_, err = run("2025", "9420.12", "--reason", "December paid at a higher bracket")
	require.NoError(t, err)
	assert.Equal(t, "books: health-declared 2025 9420.12\n\nReason: December paid at a higher bracket", lastCommitMessage(t, r))
}

func TestBooksHealthDeclared_YearNotSettled(t *testing.T) {
	// a June start: the April DRA settling 2025 is the earlier bookkeeping's
	r := newTestBooksWith(t, "--start", "2026-06")
	o := &booksHealthDeclaredOptions{year: "2025", amount: "9233.16"}
	s, _, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	assert.EqualError(t, err, "aga takes no health contributions declared for 2025: the rozliczenie roczne of 2025 is in the April DRA of 2026, which aga does not write")
}
