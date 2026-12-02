package books

import (
	"errors"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// newProblem makes a problem whose Subject and Message are English (they are
// written to derived files) and which keeps the messages to show translated.
// subject is a string shown as it is (a file path) or an i18n.Msg.
func newProblem(kind string, subject any, period string, msg i18n.Msg) Problem {
	return Problem{Kind: kind, Subject: englishOf(subject), Message: msg.English(), Period: period,
		subject: subject, msg: msg}
}

func englishOf(subject any) string {
	if m, ok := subject.(i18n.Msg); ok {
		return m.English()
	}
	s, _ := subject.(string)
	return s
}

// msgOf is the message of an error: its own when it is an i18n.Error, else
// its text as it is
func msgOf(err error) i18n.Msg {
	var e *i18n.Error
	if errors.As(err, &e) && e.Error() == err.Error() {
		return e.Msg()
	}
	return i18n.Text(err.Error())
}

// ProblemText is p in the current language, as "subject: message"; problems
// read back from a snapshot have no messages and show their English text
func ProblemText(p Problem) string {
	if p.msg.IsZero() {
		return p.String()
	}
	return SubjectText(p) + ": " + p.msg.String()
}

// SubjectText is the subject of p in the current language
func SubjectText(p Problem) string {
	if m, ok := p.subject.(i18n.Msg); ok {
		return m.String()
	}
	return p.Subject
}

// MessageText is the message of p in the current language
func MessageText(p Problem) string {
	if p.msg.IsZero() {
		return p.Message
	}
	return p.msg.String()
}

// problemKey is what makes two problems the same, for removing duplicates
type problemKey struct{ Kind, Subject, Message, Period string }

func (p Problem) key() problemKey { return problemKey{p.Kind, p.Subject, p.Message, p.Period} }

// subjectMsg is the subject of p as a message argument: the translatable
// subject, or the English text for problems without one
func (p Problem) subjectMsg() any {
	if p.subject != nil {
		return p.subject
	}
	return p.Subject
}
