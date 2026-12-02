package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/agnieszka-app/aga/internal/types"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// money must be a JSON number so jq filters like .amount > 1000 work
func TestJSONMoneyIsNumeric(t *testing.T) {
	inv := types.KSeFInvoice{
		NetAmount:   decimal.RequireFromString("100.50"),
		GrossAmount: decimal.RequireFromString("1230"),
	}

	data, err := json.Marshal(inv)
	require.NoError(t, err)

	assert.Contains(t, string(data), `"net_amount":100.5`)
	assert.Contains(t, string(data), `"gross_amount":1230`)
	assert.NotContains(t, string(data), `"net_amount":"`)
}

func TestFprintMessages(t *testing.T) {
	tests := []struct {
		name  string
		print func(w io.Writer, msg string)
		want  string
	}{
		{"success", FprintSuccess, "✓ saved\n"},
		{"error", FprintError, "Error: saved\n"},
		{"warning", FprintWarning, "Warning: saved\n"},
		{"info", FprintInfo, "ℹ saved\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			tt.print(&buf, "saved")
			assert.Equal(t, tt.want, buf.String())
		})
	}
}

func TestFprintMessage_Painted(t *testing.T) {
	tests := []struct {
		mark messageMark
		want string
	}{
		{successMark, "\x1b[32m✓\x1b[0m saved\n"},
		{errorMark, "\x1b[31mError:\x1b[0m saved\n"},
		{warningMark, "\x1b[33mWarning:\x1b[0m saved\n"},
		{infoMark, "\x1b[36mℹ\x1b[0m saved\n"},
	}
	for _, tt := range tests {
		t.Run(tt.mark.text, func(t *testing.T) {
			var buf bytes.Buffer
			fprintMessage(&buf, NewPainter(true), tt.mark, "saved")
			assert.Equal(t, tt.want, buf.String())

			buf.Reset()
			fprintMessage(&buf, NewPainter(false), tt.mark, "saved")
			assert.Equal(t, tt.mark.text+" saved\n", buf.String())
		})
	}
}

func TestFprintJSON(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FprintJSON(&buf, map[string]int{"a": 1}))
	assert.Equal(t, "{\n  \"a\": 1\n}\n", buf.String())
}

func TestFprintJSON_UnmarshalableValue(t *testing.T) {
	var buf bytes.Buffer
	err := FprintJSON(&buf, map[string]any{"ch": make(chan int)})
	require.Error(t, err)
}

func TestFprintCSV(t *testing.T) {
	var buf bytes.Buffer
	err := FprintCSV(&buf, []string{"a", "b"}, [][]string{{"1", "x,y"}, {"2", ""}})
	require.NoError(t, err)
	assert.Equal(t, "a,b\n1,\"x,y\"\n2,\n", buf.String())
}

func TestFprintTable(t *testing.T) {
	var buf bytes.Buffer
	FprintTable(&buf, []string{"Name", "Amount"}, [][]string{{"Rent", "100.00 PLN"}})

	out := buf.String()
	assert.Contains(t, out, "NAME")
	assert.Contains(t, out, "Rent")
	assert.Contains(t, out, "100.00 PLN")
}
