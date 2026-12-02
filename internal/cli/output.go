package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/shopspring/decimal"
)

func init() {
	// emit money as JSON numbers so tools like jq can compare them; amounts are
	// rounded to grosze before output, so no float precision is lost in practice
	decimal.MarshalJSONWithoutQuotes = true
}

// messageMark is the prefix of a kind of message and the painter's style
// for it
type messageMark struct {
	text  string
	paint func(Painter, string) string
}

var (
	successMark = messageMark{"✓", Painter.Success}
	errorMark   = messageMark{"Error:", Painter.Error}
	warningMark = messageMark{"Warning:", Painter.Warning}
	infoMark    = messageMark{"ℹ", Painter.Info}
)

// fprintMessage writes message after its mark, painted by p
func fprintMessage(w io.Writer, p Painter, mark messageMark, message string) {
	fmt.Fprintf(w, "%s %s\n", mark.paint(p, mark.text), message)
}

// PrintTable prints data in a formatted table to stdout
func PrintTable(headers []string, rows [][]string) {
	FprintTable(os.Stdout, headers, rows)
}

// FprintTable writes data in a formatted table to w
func FprintTable(w io.Writer, headers []string, rows [][]string) {
	// the library's header formatting splits words at case changes ("KSeF"
	// became "K SE F"), so headers are upper-cased here instead
	table := tablewriter.NewTable(w, tablewriter.WithHeaderAutoFormat(tw.Off))

	if len(headers) > 0 {
		headerData := make([]any, len(headers))
		for i, h := range headers {
			headerData[i] = strings.ToUpper(h)
		}
		table.Header(headerData...)
	}

	for _, row := range rows {
		rowData := make([]any, len(row))
		for i, cell := range row {
			rowData[i] = cell
		}
		table.Append(rowData...)
	}

	table.Render()
}

// PrintJSON prints data as formatted JSON to stdout
func PrintJSON(data any) error {
	return FprintJSON(os.Stdout, data)
}

// FprintJSON writes data as formatted JSON to w, in colour on a terminal
func FprintJSON(w io.Writer, data any) error {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(data); err != nil {
		return err
	}
	return FwriteJSON(w, buf.Bytes())
}

// FwriteJSON writes JSON that is already encoded to w, in colour on a
// terminal; elsewhere the bytes go out as they are
func FwriteJSON(w io.Writer, data []byte) error {
	_, err := w.Write(PainterFor(w).JSON(data))
	return err
}

// PrintCSV prints data as CSV to stdout
func PrintCSV(headers []string, rows [][]string) error {
	return FprintCSV(os.Stdout, headers, rows)
}

// FprintCSV writes data as CSV to w
func FprintCSV(w io.Writer, headers []string, rows [][]string) error {
	writer := csv.NewWriter(w)
	defer writer.Flush()

	if err := writer.Write(headers); err != nil {
		return err
	}

	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			return err
		}
	}

	return nil
}

// PrintSuccess prints a success message with a checkmark to stdout
func PrintSuccess(message string) {
	FprintSuccess(os.Stdout, message)
}

// FprintSuccess writes a success message with a checkmark to w
func FprintSuccess(w io.Writer, message string) {
	fprintMessage(w, PainterFor(w), successMark, message)
}

// PrintError prints an error message to stderr
func PrintError(message string) {
	FprintError(os.Stderr, message)
}

// FprintError writes an error message to w
func FprintError(w io.Writer, message string) {
	fprintMessage(w, PainterFor(w), errorMark, message)
}

// PrintWarning prints a warning message to stdout
func PrintWarning(message string) {
	FprintWarning(os.Stdout, message)
}

// FprintWarning writes a warning message to w
func FprintWarning(w io.Writer, message string) {
	fprintMessage(w, PainterFor(w), warningMark, message)
}

// PrintInfo prints an info message to stdout
func PrintInfo(message string) {
	FprintInfo(os.Stdout, message)
}

// FprintInfo writes an info message to w
func FprintInfo(w io.Writer, message string) {
	fprintMessage(w, PainterFor(w), infoMark, message)
}
