package cmd

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// prompter reads whole lines of interactive input. fmt.Scanln stops at the
// first space, which split an answer with spaces across two prompts.
type prompter struct {
	in  *bufio.Scanner
	out io.Writer
}

func newPrompter(r io.Reader, w io.Writer) *prompter {
	return &prompter{in: bufio.NewScanner(r), out: w}
}

// line prints label and returns the next input line, trimmed. ok is false once
// input is exhausted.
func (p *prompter) line(label string) (text string, ok bool) {
	text, err := p.answer(label)
	return text, err == nil
}

// answer prints label and returns the next input line, trimmed (an empty
// line is ""); io.EOF once input is exhausted, or the error reading it
func (p *prompter) answer(label string) (string, error) {
	fmt.Fprint(p.out, label)
	if !p.in.Scan() {
		fmt.Fprintln(p.out)
		if err := p.in.Err(); err != nil {
			return "", err
		}
		return "", io.EOF
	}
	return strings.TrimSpace(p.in.Text()), nil
}
