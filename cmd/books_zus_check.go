package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// --- books zus-check ---

// booksZUSCheckOptions holds the flags of books zus-check
type booksZUSCheckOptions struct {
	from    string
	zusType string
	json    bool
}

func newBooksZUSCheckCmd() *cobra.Command {
	o := &booksZUSCheckOptions{}
	cmd := &cobra.Command{
		Use:   "zus-check",
		Short: "Show which ZUS statuses can be recorded from a month",
		Long: `Show, for each ZUS type, whether books zus-status would accept it from a month,
why not, and the earliest month it would. Nothing is written.

Without --from the month after the latest open month is checked. With --type
only that type is checked, and the command fails when it is not allowed.`,
		Example: `  aga books zus-check
  aga books zus-check --from 2027-01 --type small-plus
  aga books zus-check --from 2027-01 --json`,
		Args: cobra.NoArgs,
	}
	cmd.RunE = runOnBooks(func(_ context.Context, r *repo.Repo, s ioStreams) error { return o.run(r, s) })
	o.bindFlags(cmd)
	return cmd
}

func (o *booksZUSCheckOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.from, "from", "", "Month to check (YYYY-MM; default: the month after the latest open month)")
	cmd.Flags().StringVar(&o.zusType, "type", "", "Check only this type: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)")
	cmd.Flags().BoolVarP(&o.json, "json", "j", false, "Print JSON")
}

// zusCheckResult is the JSON output of books zus-check
type zusCheckResult struct {
	Month   books.Month       `json:"month"`
	InForce *zusInForce       `json:"in_force"`
	Options []books.ZUSOption `json:"options"`
}

type zusInForce struct {
	Type       string      `json:"type"`
	From       books.Month `json:"from"`
	Sickness   bool        `json:"sickness_insurance"`
	ReliefEnds *books.Date `json:"relief_ends,omitempty"`
}

func (o *booksZUSCheckOptions) run(r *repo.Repo, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	l := state.ledger
	m, err := o.month(l, state.inputs.Opening)
	if err != nil {
		return err
	}
	want := ""
	if o.zusType != "" {
		if want, err = parseZUSType(o.zusType); err != nil {
			return err
		}
	}

	result := zusCheckResult{Month: m}
	if st, ok := l.ZUSStatusFor(m); ok {
		result.InForce = &zusInForce{Type: st.Type, From: st.From, Sickness: st.Sickness}
		if st.Type == books.ZUSStartRelief && st.BusinessStart != nil {
			end := books.ReliefEnd(*st.BusinessStart)
			result.InForce.ReliefEnds = &end
		}
	}
	for _, opt := range l.ZUSOptions(m) {
		if want == "" || opt.Type == want {
			result.Options = append(result.Options, opt)
		}
	}

	if o.json {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		if err := cli.FwriteJSON(s.out, append(data, '\n')); err != nil {
			return err
		}
	} else {
		writeZUSCheck(s, result)
	}
	if want != "" && !result.Options[0].Allowed {
		return i18n.Errorf("%s is not possible from %s", strings.ReplaceAll(want, "_", "-"), m)
	}
	return nil
}

// month is --from, else the month after the latest open month, the month
// after the last closed one, the books start or the current month
func (o *booksZUSCheckOptions) month(l *books.Ledger, opening *books.Opening) (books.Month, error) {
	switch {
	case o.from != "":
		return books.ParseMonth(o.from)
	case len(l.Open) > 0:
		return l.Open[len(l.Open)-1].Next(), nil
	case len(l.Closed) > 0:
		return l.Closed[len(l.Closed)-1].Month.Next(), nil
	case opening != nil:
		return opening.Start, nil
	}
	return booksToday().Month(), nil
}

func writeZUSCheck(s ioStreams, res zusCheckResult) {
	p := cli.PainterFor(s.out)
	switch in := res.InForce; {
	case in == nil:
		fprintLabeled(s.out, p, i18n.Sprintf("ZUS status in force: none\n"))
	case in.ReliefEnds != nil:
		fprintLabeled(s.out, p, i18n.Sprintf("ZUS status in force: %s from %s (until %s)\n", books.ZUSTypeName(in.Type), in.From, in.ReliefEnds))
	case in.Sickness:
		fprintLabeled(s.out, p, i18n.Sprintf("ZUS status in force: %s from %s, with sickness insurance (chorobowe)\n", books.ZUSTypeName(in.Type), in.From))
	default:
		fprintLabeled(s.out, p, i18n.Sprintf("ZUS status in force: %s from %s\n", books.ZUSTypeName(in.Type), in.From))
	}
	fprintLabeled(s.out, p, i18n.Sprintf("Month: %s\n\n", res.Month))

	// laid out first, then painted, so the colour codes do not count as width
	var table bytes.Buffer
	w := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	i18n.Fprintf(w, "TYPE\tALLOWED\tEARLIEST\tREASON\n")
	for _, opt := range res.Options {
		allowed, earliest, reason := i18n.T("no"), "-", opt.ReasonText()
		if opt.Allowed {
			allowed, earliest, reason = i18n.T("yes"), res.Month.String(), opt.NoteText()
		} else if opt.Earliest != nil {
			earliest = opt.Earliest.String()
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", strings.ReplaceAll(opt.Type, "_", "-"), allowed, earliest, reason)
	}
	w.Flush()
	fmt.Fprint(s.out, paintColumns(p, table.String()))
}

func init() {
	booksCmd.AddCommand(newBooksZUSCheckCmd())
}
