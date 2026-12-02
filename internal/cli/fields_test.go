package cli

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFields(t *testing.T) {
	var f Fields
	f.Add("ID", "1")
	f.Add("Описание", "x")
	f.Add("Data", "2026-10-06")
	var buf bytes.Buffer
	f.Fprint(&buf, "  ")
	assert.Equal(t, "  ID:       1\n  Описание: x\n  Data:     2026-10-06\n", buf.String())
}

func TestAlign(t *testing.T) {
	var a, b Fields
	a.Add("Net", "1")
	b.Add("Gross Amount", "2")
	Align(&a, &b)
	var buf bytes.Buffer
	a.Fprint(&buf, "")
	b.Fprint(&buf, "")
	assert.Equal(t, "Net:          1\nGross Amount: 2\n", buf.String())
}

func TestFields_Painted(t *testing.T) {
	var f Fields
	f.Add("ID", "1")
	f.Add("Описание", "x")
	var on, off bytes.Buffer
	f.FprintWith(&on, NewPainter(true), "  ")
	f.FprintWith(&off, NewPainter(false), "  ")
	assert.Equal(t, "  \x1b[34mID:\x1b[0m       1\n  \x1b[34mОписание:\x1b[0m x\n", on.String(),
		"blue labels, the padding outside the colour")
	assert.Equal(t, "  ID:       1\n  Описание: x\n", off.String())
	assert.Equal(t, off.String(), strip(on.String()))
}

func TestAlign_Painted(t *testing.T) {
	var a, b Fields
	a.Add("Net", "1")
	b.Add("Gross Amount", "2")
	Align(&a, &b)
	var buf bytes.Buffer
	a.FprintWith(&buf, NewPainter(true), "")
	b.FprintWith(&buf, NewPainter(true), "")
	assert.Equal(t, "Net:          1\nGross Amount: 2\n", strip(buf.String()))
}

func TestFprintTable_Headers(t *testing.T) {
	var buf bytes.Buffer
	FprintTable(&buf, []string{"KSeF Reference", "Invoice #", "Дата"}, [][]string{{"a", "b", "c"}})
	assert.Contains(t, buf.String(), "│ KSEF REFERENCE │ INVOICE # │ ДАТА │")
}
