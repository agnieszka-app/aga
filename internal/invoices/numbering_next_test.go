package invoices

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextNumbers(t *testing.T) {
	issue := books.NewDate(2026, 12, 31)
	period := func(m books.Month) books.Period { return books.Period{From: m.FirstDay(), To: m.LastDay()} }
	november := books.NewMonth(2026, 11)
	client := func(id, numbering string) Client { return Client{ID: id, Numbering: numbering} }
	existing := []Existing{
		{Number: "2/2026", Client: "a", ServicePeriod: period(books.NewMonth(2026, 10))},
		{Number: "3/2026", Client: "a", ServicePeriod: period(november)},
		{Number: "N-11/2026", Client: "n", ServicePeriod: period(november)},
	}
	type line struct {
		number, month, after string
		clients, shared      []string
		taken                bool
	}
	tests := []struct {
		name      string
		numbering string
		clients   []Client
		issue     books.Date
		period    *books.Month
		want      []line
	}{
		{"no client yet", "{n}/{yyyy}", nil, issue, nil, []line{{number: "4/2026", after: "3/2026"}}},
		{"one count for two", "{n}/{yyyy}", []Client{client("a", ""), client("b", "")}, issue, nil, []line{{number: "4/2026", after: "3/2026", clients: []string{"a", "b"}}}},
		{"a new year", "{n}/{yyyy}", []Client{client("a", "")}, books.NewDate(2027, 1, 2), nil, []line{{number: "1/2027", clients: []string{"a"}}}},
		{"the profile's first, with no client", "{n}/{yyyy}", []Client{client("a", "A/{yyyy}/{n}")}, issue, nil,
			[]line{{number: "4/2026", after: "3/2026"}, {number: "A/2026/1", clients: []string{"a"}}}},
		{"a client's own text of the profile's", "{n}/{yyyy}", []Client{client("a", "{n}/{yyyy}")}, issue, nil, []line{{number: "4/2026", after: "3/2026", clients: []string{"a"}}}},
		// a was invoiced for november, so its next is december; b for none
		{"months of one count", "{n:year}/{mm:service}/{yyyy:service}", []Client{client("a", ""), client("b", "")}, books.NewDate(2027, 1, 2), nil,
			[]line{{number: "1/12/2026", month: "2026-12", clients: []string{"a"}}, {number: "1/01/2027", month: "2027-01", clients: []string{"b"}}}},
		{"two months of one year's count", "{n:year}/{mm:service}/{yyyy:service}", []Client{client("a", ""), client("b", "")}, books.NewDate(2026, 12, 1), nil,
			[]line{{number: "1/12/2026", month: "2026-12", clients: []string{"a", "b"}}}},
		{"no count, taken", "N-{mm:service}/{yyyy}", []Client{client("n", "")}, issue, &november, []line{{number: "N-11/2026", month: "2026-11", clients: []string{"n"}, taken: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list, err := NextNumbers(Profile{Numbering: tt.numbering}, tt.clients, existing, tt.issue, tt.period)
			require.NoError(t, err)
			kor := list[len(list)-1]
			assert.True(t, kor.Correction)
			assert.Equal(t, "KOR/"+tt.issue.String()[:4]+"/"+tt.issue.String()[5:7]+"/001", kor.Number)
			var got []line
			for _, n := range list[:len(list)-1] {
				assert.False(t, n.Correction)
				l := line{number: n.Number, after: n.After, clients: n.Clients, shared: n.SharedWith, taken: n.Taken}
				if !n.Month.IsZero() {
					l.month = n.Month.String()
				}
				got = append(got, l)
				assert.Equal(t, n.Pattern.String() == tt.numbering, n.Profile)
			}
			assert.Equal(t, tt.want, got)
		})
	}

	// one count through the months: the first draft takes it
	list, err := NextNumbers(Profile{Numbering: "{n:year}/{mm:service}/{yyyy:service}"}, []Client{client("a", ""), client("n", "")},
		[]Existing{{Number: "5/10/2026", Client: "a", ServicePeriod: period(books.NewMonth(2026, 10))}, {Number: "6/11/2026", Client: "n", ServicePeriod: period(november)}},
		books.NewDate(2026, 12, 1), nil)
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, []string{"7/11/2026", "7/12/2026"}, []string{list[0].Number, list[1].Number})
	assert.Equal(t, []string{"n"}, list[0].SharedWith)
	assert.Equal(t, []string{"a"}, list[1].SharedWith)

	// corrections counted with the invoices
	list, err = NextNumbers(Profile{Numbering: "{n}/{yyyy}", CorrectionNumbering: "{n}/{yyyy}"}, []Client{client("a", "")}, existing, issue, nil)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{"4/2026", "4/2026"}, []string{list[0].Number, list[1].Number})
	assert.Equal(t, []string{"a"}, list[1].SharedWith)
	assert.True(t, list[1].Profile && list[1].ForAll)

	// a client's own numbering of corrections, and one that writes the profile's
	a, b, c := client("a", ""), client("b", ""), client("c", "")
	a.CorrectionNumbering, b.CorrectionNumbering = "KOR/123/{mm}{yyyy}/{n}", DefaultCorrectionNumbering
	list, err = NextNumbers(Profile{Numbering: "{n}/{yyyy}"}, []Client{a, b, c}, []Existing{{Number: "KOR/123/122026/1"}}, books.NewDate(2026, 12, 31), nil)
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, []string{"b", "c"}, list[1].Clients)
	assert.True(t, list[1].Correction && list[1].Profile && !list[1].ForAll)
	assert.Equal(t, "KOR/2026/12/001", list[1].Number)
	assert.Equal(t, []string{"a"}, list[2].Clients)
	assert.True(t, list[2].Correction && !list[2].Profile && !list[2].ForAll)
	assert.Equal(t, "KOR/123/122026/2", list[2].Number)

	_, err = NextNumbers(Profile{Numbering: "{n}"}, nil, nil, issue, nil)
	require.ErrorContains(t, err, "has no year")
}
