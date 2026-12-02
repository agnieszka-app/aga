package books

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	old := i18n.Current()
	i18n.Set(l)
	t.Cleanup(func() { i18n.Set(old) })
}

func TestProblemWithSubject(t *testing.T) {
	p := InputProblem("invoice", i18n.M("%s is required", "payment.due_date"))
	q := p.WithSubject(i18n.M("client %s", "northwind"))

	setLang(t, i18n.PL)
	assert.Equal(t, "client northwind", q.Subject, "the subject stays English for files")
	assert.Equal(t, "klient northwind: payment.due_date jest wymagane", ProblemText(q))
	assert.Equal(t, p.Kind, q.Kind)
	assert.Equal(t, "invoice", p.Subject, "the original is unchanged")

	back := Problem{Kind: "invalid_input", Subject: "invoice", Message: "broken"}.WithSubject("invoices/profile.json")
	assert.Equal(t, "invoices/profile.json: broken", ProblemText(back), "a problem without a message keeps its English text")
}

func TestProblemText(t *testing.T) {
	_, p := SelectRate(nil, "EUR", mustDate("2026-09-30"))
	require.NotNil(t, p)

	setLang(t, i18n.PL)
	assert.Equal(t, "EUR rate for 2026-09-30: not fetched yet (run: aga books fx-fetch)", p.String(), "String stays English")
	assert.Equal(t, "kurs EUR na 2026-09-30: jeszcze nie pobrany (uruchom: aga books fx-fetch)", ProblemText(*p))
	assert.Equal(t, "kurs EUR na 2026-09-30", SubjectText(*p))

	b, err := json.Marshal(*p)
	require.NoError(t, err)
	assert.Equal(t, `{"kind":"fx_missing","subject":"EUR rate for 2026-09-30","message":"not fetched yet (run: aga books fx-fetch)"}`,
		string(b), "JSON is English and unchanged")

	var back Problem
	require.NoError(t, json.Unmarshal(b, &back))
	assert.Equal(t, p.String(), ProblemText(back), "a problem read from a snapshot shows its English text")
	assert.Equal(t, p.Message, MessageText(back))
}

func TestProblemText_FileSubjectAndErrors(t *testing.T) {
	setLang(t, i18n.PL)
	p := newProblem("invalid_input", "inputs/notes.txt", "", i18n.M("unexpected file in inputs/"))
	assert.Equal(t, "inputs/notes.txt: nieoczekiwany plik w inputs/", ProblemText(p), "a path subject is shown as it is")

	plain := newProblem("invalid_input", "x.json", "", msgOf(errors.New("decode: bad 100% json")))
	assert.Equal(t, "x.json: decode: bad 100% json", ProblemText(plain), "foreign error text verbatim")

	translated := newProblem("invalid_input", "x.json", "", msgOf(i18n.NewError("settings are missing")))
	assert.Equal(t, "settings are missing", translated.Message)
	assert.Equal(t, "x.json: brak ustawień", ProblemText(translated))
}

func TestSortProblems_DeduplicatesByText(t *testing.T) {
	a := newProblem("fx_missing", "s", "2026-09", i18n.M("settings are missing"))
	b := newProblem("fx_missing", "s", "2026-09", i18n.Text("settings are missing"))
	assert.Len(t, sortProblems([]Problem{a, b}), 1, "same English text is the same problem")
}

func TestValidationProblems_Translated(t *testing.T) {
	z := ZUSPayment{Date: mustDate("2026-10-18"), ForMonth: NewMonth(2026, 10), Social: NewMoney(dec("-1"))}
	probs := z.Validate()
	require.Len(t, probs, 1)
	assert.Equal(t, "ZUS payment 2026-10-18: social, labour_fund and health cannot be negative", probs[0].String(), "English data unchanged")

	setLang(t, i18n.PL)
	assert.Equal(t, "wpłata ZUS 2026-10-18: social, labour_fund i health nie mogą być ujemne", ProblemText(probs[0]))
}

func TestDecodeErrors_Translated(t *testing.T) {
	_, err := Decode[ZUSPayment]([]byte(`{"schema":"zus-payment/v1","date":"18.10.2026"}`))
	require.Error(t, err)
	assert.Equal(t, `decode zus-payment/v1: invalid date "18.10.2026", expected YYYY-MM-DD`, err.Error(), "English text unchanged")

	setLang(t, i18n.PL)
	assert.Equal(t, `odczyt zus-payment/v1: nieprawidłowa data "18.10.2026", oczekiwano RRRR-MM-DD`, i18n.Localize(err),
		"the date error inside the decode error is translated too")

	_, err = ParseMonth("2026/10")
	assert.Equal(t, `nieprawidłowy miesiąc "2026/10", oczekiwano RRRR-MM`, i18n.Localize(err))

	err = CheckStemCollision("FV-1", []string{"FV/1"})
	assert.ErrorIs(t, err, ErrStemCollision)
	assert.Equal(t, `numery faktur dają tę samą nazwę pliku: "FV-1" i "FV/1"`, i18n.Localize(err))
}
