package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// booksParamsOptions holds the argument and flags of books params
type booksParamsOptions struct {
	year                string
	minimumWage         string
	forecastAverageWage string
	q4AverageWage       string
	smallPlusLimit      string
	healthBrackets      string
	replace             bool
}

func newBooksParamsCmd() *cobra.Command {
	o := &booksParamsOptions{}
	cmd := &cobra.Command{
		Use:   "params <YYYY>",
		Short: "Write the year's ZUS parameters into the books",
		Long: `Write the yearly figures the ZUS contributions follow into
inputs/params/<year>.json and commit them.

Only three figures change every year:
  --minimum-wage           the minimum wage, from the Rada Ministrów regulation
                           in Dziennik Ustaw (by 15 September of the year before)
  --forecast-average-wage  the forecast average wage, from the budget act
  --q4-average-wage        the average wage in the enterprise sector including
                           profit payouts in Q4 of the year before, from the
                           Prezes GUS notice (around 20 January)
aga knows them for the years it ships; for another year give all three. The
social rates and bases and the brackets of the health contribution (składka
zdrowotna) come from the law, and the Mały ZUS Plus revenue limit is 120000.00
unless --small-plus-revenue-limit says otherwise. When the law changes the
health brackets before aga knows it, give them with --health-brackets.

A file with other figures is kept, and the differences listed, unless
--replace is given.`,
		Example: `  aga books params 2026
  aga books params 2027 --minimum-wage 4950 --forecast-average-wage 10000 --q4-average-wage 9700
  aga books params 2028 --health-brackets 70000:0.6,350000:1,:1.8 --replace`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.year = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksParamsCmd())
}

func (o *booksParamsOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.minimumWage, "minimum-wage", "", "Minimum wage of the year, in PLN")
	cmd.Flags().StringVar(&o.forecastAverageWage, "forecast-average-wage", "", "Forecast average wage of the year, in PLN")
	cmd.Flags().StringVar(&o.q4AverageWage, "q4-average-wage", "", "Average wage in the enterprise sector including profit payouts in Q4 of the year before, in PLN")
	cmd.Flags().StringVar(&o.smallPlusLimit, "small-plus-revenue-limit", "", "Highest revenue of the year before that allows Mały ZUS Plus, in PLN (default 120000.00)")
	cmd.Flags().StringVar(&o.healthBrackets, "health-brackets", "", "Health contribution brackets as UP_TO:FRACTION items, the last one :FRACTION (e.g. 60000:0.6,300000:1,:1.8)")
	cmd.Flags().BoolVar(&o.replace, "replace", false, "Replace a params file with other figures")
}

func (o *booksParamsOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	year, err := strconv.Atoi(o.year)
	if err != nil {
		return i18n.Errorf("invalid year %q", o.year)
	}
	p, allShipped, err := o.params(year)
	if err != nil {
		return err
	}
	data, err := books.MarshalDocument(p)
	if err != nil {
		return err
	}
	// a hand edit is uncommitted, not "other figures"
	if err := r.RequireClean(ctx); err != nil {
		return err
	}

	rel := books.ParamsPath(year)
	subject := commitf("params %d", year)
	if r.Exists(rel) {
		old, err := r.ReadFile(rel)
		if err != nil {
			return err
		}
		existing, decodeErr := books.Decode[books.Params](old)
		switch {
		case decodeErr != nil && !o.replace:
			return i18n.Errorf("%s cannot be read (%v): add --replace to write these figures", rel, decodeErr)
		case decodeErr == nil:
			canonical, err := books.MarshalDocument(existing)
			if err != nil {
				return err
			}
			if bytes.Equal(canonical, data) {
				i18n.Fprintf(s.out, "%s already has these figures\n", rel)
				return nil
			}
			if !o.replace {
				return i18n.Errorf("%s has other figures:\n  %s\nadd --replace to write these", rel, strings.Join(paramsDiff(canonical, data), "\n  "))
			}
		}
		subject = commitf("params %d (replaced)", year)
	}

	if err := recordBooksChange(ctx, r, s, booksChange{subject: subject, write: func() error { return r.WriteFile(rel, data) }}); err != nil {
		return err
	}
	if allShipped {
		i18n.Fprintf(s.out, "ZUS parameters %s: aga's figures, check them against the ZUS announcements\n", strconv.Itoa(year))
	} else {
		i18n.Fprintf(s.out, "ZUS parameters %d: the figures you gave, the rest aga's\n", year)
	}
	return nil
}

// params builds year's document from aga's wages or the wage flags, the
// statutory figures and the overrides; allShipped tells whether every figure is
// aga's
func (o *booksParamsOptions) params(year int) (p books.Params, allShipped bool, err error) {
	if year < books.FirstParamsYear() {
		return p, false, i18n.Errorf("aga knows the ZUS figures from %d on: write %s yourself and run books replay", books.FirstParamsYear(), books.ParamsPath(year))
	}
	w, shipped := books.ShippedWages(year)
	var missing []string
	for _, f := range []struct {
		flag, value string
		dst         *books.Money
	}{
		{"minimum-wage", o.minimumWage, &w.MinimumWage},
		{"forecast-average-wage", o.forecastAverageWage, &w.ForecastAverageWage},
		{"q4-average-wage", o.q4AverageWage, &w.Q4AverageWagePrevYear},
	} {
		if f.value == "" {
			missing = append(missing, "--"+f.flag)
			continue
		}
		if *f.dst, err = parseAmountFlag(f.flag, f.value); err != nil {
			return p, false, err
		}
	}
	switch {
	case !shipped && len(missing) == 3:
		return p, false, i18n.Errorf("aga has no ZUS figures for %d yet: give --minimum-wage, --forecast-average-wage and --q4-average-wage (aga next says where to find them), or update aga", year)
	case !shipped && len(missing) > 0:
		return p, false, i18n.Errorf("aga has no %d figures to take %s from: give them too", year, strings.Join(missing, ", "))
	}

	if p, err = books.NewParams(year, w); err != nil {
		return p, false, err
	}
	if o.smallPlusLimit != "" {
		limit, err := parseAmountFlag("small-plus-revenue-limit", o.smallPlusLimit)
		if err != nil {
			return p, false, err
		}
		p.SmallPlusRevenueLimit = &limit
	}
	if o.healthBrackets != "" {
		if p.Health.Brackets, err = parseHealthBrackets(o.healthBrackets); err != nil {
			return p, false, err
		}
	}
	if probs := p.Validate(); len(probs) > 0 {
		return p, false, problemsError(probs)
	}
	allShipped = shipped && len(missing) == 3 && o.smallPlusLimit == "" && o.healthBrackets == ""
	return p, allShipped, nil
}

// parseAmountFlag reads a positive amount in PLN with at most two decimals
func parseAmountFlag(flag, value string) (books.Money, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || !d.IsPositive() || !d.Equal(d.Round(2)) {
		return books.Money{}, i18n.Errorf("invalid --%s %q: give a positive amount in PLN", flag, value)
	}
	return books.NewMoney(d), nil
}

// parseHealthBrackets reads UP_TO:FRACTION items separated by commas, the open
// top bracket written :FRACTION; their order is left to Params.Validate
func parseHealthBrackets(value string) ([]books.HealthBracket, error) {
	var brackets []books.HealthBracket
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		upTo, fraction, ok := strings.Cut(item, ":")
		f, err := decimal.NewFromString(fraction)
		if !ok || err != nil || !f.IsPositive() {
			return nil, i18n.Errorf("invalid --health-brackets item %q: use UP_TO:FRACTION, the last one :FRACTION", item)
		}
		b := books.HealthBracket{BaseFraction: books.NewFraction(f)}
		if upTo != "" {
			m, err := decimal.NewFromString(upTo)
			if err != nil || !m.IsPositive() || !m.Equal(m.Round(2)) {
				return nil, i18n.Errorf("invalid --health-brackets item %q: use UP_TO:FRACTION, the last one :FRACTION", item)
			}
			money := books.NewMoney(m)
			b.UpTo = &money
		}
		brackets = append(brackets, b)
	}
	return brackets, nil
}

// paramsDiff lists the figures that differ between two canonical params
// documents as "path old → new", sorted by path
func paramsDiff(oldDoc, newDoc []byte) []string {
	before, after := flattenJSON(oldDoc), flattenJSON(newDoc)
	paths := map[string]bool{}
	for p := range before {
		paths[p] = true
	}
	for p := range after {
		paths[p] = true
	}
	var lines []string
	for p := range paths {
		if before[p] == after[p] {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s %s → %s", p, orNone(before, p), orNone(after, p)))
	}
	sort.Strings(lines)
	return lines
}

func orNone(values map[string]string, path string) string {
	if v, ok := values[path]; ok {
		return v
	}
	return i18n.T("(none)")
}

// flattenJSON maps every leaf of a JSON document to its path, such as
// health.brackets[1].up_to
func flattenJSON(data []byte) map[string]string {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	out := map[string]string{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				if prefix != "" {
					k = prefix + "." + k
				}
				walk(k, child)
			}
		case []any:
			for i, child := range v {
				walk(fmt.Sprintf("%s[%d]", prefix, i), child)
			}
		default:
			out[prefix] = fmt.Sprint(v)
		}
	}
	walk("", doc)
	return out
}
