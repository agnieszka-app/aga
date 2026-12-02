package fa3

import (
	"bytes"
	_ "embed"
	"html/template"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
)

//go:embed render.html.tmpl
var renderTemplate string

var printTemplate = template.Must(template.New("invoice").Funcs(template.FuncMap{
	"money": func(m any) string {
		if p, ok := m.(*books.Money); ok {
			return plMoney(*p)
		}
		return plMoney(m.(books.Money))
	},
	"account": groupAccount,
	"abs":     func(m books.Money) books.Money { return books.NewMoney(m.Abs()) },
	// vatTotal is the VAT of every rate of the "W tym" table together
	"vatTotal": func(rates []ViewRateTotal) books.Money {
		sum := decimal.Zero
		for _, r := range rates {
			sum = sum.Add(r.VAT.Decimal)
		}
		return books.NewMoney(sum)
	},
	"svg": func(s string) template.HTML { return template.HTML(s) }, // the QR code aga drew
	"rate": func(r string) string {
		switch r {
		case "np":
			return r + "./na."
		case rateExempt:
			return r + "./ex."
		}
		return r + "%"
	},
}).Parse(renderTemplate))

// RenderHTML lays out the client copy of v as one A4 page of HTML, in the
// layout of the invoices inFakt prints, Polish and English; open it in a
// browser and print it to PDF. A draft is marked PROJEKT / DRAFT and has no QR
// code; a pending invoice shows OFFLINE under the code
func RenderHTML(v InvoiceView) ([]byte, error) {
	p := printView{InvoiceView: v}
	for _, n := range v.Notes {
		if n == noteCash {
			p.Cash = true // printed under the title, as inFakt does
			continue
		}
		p.Notes = append(p.Notes, n)
	}
	var b bytes.Buffer
	if err := printTemplate.Execute(&b, p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// printView is what the template lays out: the view, with the "metoda
// kasowa" note apart from the others
type printView struct {
	InvoiceView
	Cash  bool
	Notes []string
}

// plMoney writes an amount as Polish invoices do: 6 382,00
func plMoney(m books.Money) string {
	s := m.StringFixed(2)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, cents, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteRune(' ') // a space that keeps the amount on one line
		}
		b.WriteRune(r)
	}
	return sign + b.String() + "," + cents
}

// groupAccount writes an account number in groups of four: PL61 1090 1014 …
func groupAccount(s string) string {
	var groups []string
	for len(s) > 4 {
		groups, s = append(groups, s[:4]), s[4:]
	}
	return strings.Join(append(groups, s), " ")
}
