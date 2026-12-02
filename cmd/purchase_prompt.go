package cmd

import (
	"errors"
	"io"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// answerKind is what an answer to the purchase question asks for
type answerKind int

const (
	// answerLater leaves the purchase for later: not now, or an empty line
	answerLater answerKind = iota
	// answerEnd is the end of input: the purchase is left, and a walk ends
	answerEnd
	answerBook
	answerSkip
	// answerStop ends a walk
	answerStop
	// answerChange changes the lines' choices, then the question is asked
	// again
	answerChange
)

// purchaseAnswer is an answer to the purchase question
type purchaseAnswer struct {
	kind    answerKind
	changes lineChanges
}

// the answers in every output language: the English letters work in all of
// them, as confirm takes y in all of them
var (
	bookWords  = map[string]bool{"y": true, "yes": true, "t": true, "tak": true}
	skipWords  = map[string]bool{"s": true, "skip": true, "p": true, "pomiń": true}
	laterWords = map[string]bool{"": true, "n": true, "no": true, "nie": true}
	stopWords  = map[string]bool{"q": true, "quit": true, "k": true, "koniec": true}
)

// parsePurchaseAnswer reads one answer to the purchase question; stop is
// an answer only in a walk
func parsePurchaseAnswer(text string, walk bool) (purchaseAnswer, error) {
	word := strings.ToLower(strings.TrimSpace(text))
	switch {
	case bookWords[word]:
		return purchaseAnswer{kind: answerBook}, nil
	case skipWords[word]:
		return purchaseAnswer{kind: answerSkip}, nil
	case laterWords[word]:
		return purchaseAnswer{kind: answerLater}, nil
	case walk && stopWords[word]:
		return purchaseAnswer{kind: answerStop}, nil
	}
	var c lineChanges
	for _, token := range strings.FieldsFunc(word, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' }) {
		if !strings.Contains(token, "=") {
			return purchaseAnswer{}, i18n.NewError("%q is not an answer: give y, s, N or changes such as 1=half 2=asset in=2026-12", strings.TrimSpace(text))
		}
		var err error
		if v, ok := strings.CutPrefix(token, "in="); ok {
			err = c.addMonth(v)
		} else {
			err = c.addLine(token)
		}
		if err != nil {
			return purchaseAnswer{}, err
		}
	}
	return purchaseAnswer{kind: answerChange, changes: c}, nil
}

// askPurchase asks the purchase question until it gets an answer it can
// read; a problem with an answer is printed and the question asked again.
// The end of input is answerEnd.
func askPurchase(s ioStreams, walk bool) (purchaseAnswer, error) {
	question := i18n.T("Book it? y book, s skip, N not now, or changes such as 1=half 2=asset in=YYYY-MM: ")
	if walk {
		question = i18n.T("Book it? y book, s skip, N not now, q stop, or changes such as 1=half 2=asset in=YYYY-MM: ")
	}
	for {
		text, err := s.prompts().answer(question)
		if errors.Is(err, io.EOF) {
			return purchaseAnswer{kind: answerEnd}, nil
		}
		if err != nil {
			return purchaseAnswer{}, err
		}
		a, err := parsePurchaseAnswer(text, walk)
		if err != nil {
			i18n.Fprintf(s.out, "%s\n", i18n.Localize(err))
			continue
		}
		return a, nil
	}
}

// askSkipReason asks why a purchase is skipped until the answer is not
// empty; ok is false at the end of input
func askSkipReason(s ioStreams) (reason string, ok bool, err error) {
	for {
		text, err := s.prompts().answer(i18n.T("Reason: "))
		if errors.Is(err, io.EOF) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if text != "" {
			return text, true, nil
		}
	}
}
