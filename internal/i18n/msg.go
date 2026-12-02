package i18n

import (
	"errors"
	"fmt"
)

// Msg is a message kept as its English key and arguments, so it can be
// rendered in English for data written to files and in the current language
// on screen. Arguments may themselves be Msg values or errors carrying one.
type Msg struct {
	key  string
	args []any
	// verbatim is text that is never translated nor formatted
	verbatim bool
}

// M makes a message
func M(key string, args ...any) Msg { return Msg{key: key, args: args} }

// Text makes a message of text that is shown as it is in every language, such
// as an error from another package
func Text(s string) Msg { return Msg{key: s, verbatim: true} }

// IsZero reports whether m holds no message
func (m Msg) IsZero() bool { return m.key == "" }

// English renders the message in English, for files and logs
func (m Msg) English() string {
	if m.verbatim {
		return m.key
	}
	return fmt.Sprintf(m.key, renderArgs(m.args, EN)...)
}

// String renders the message in the current language
func (m Msg) String() string { return m.render(current) }

// Error is an error whose Error text is English, so it can end up in files,
// while Localize shows it in the current language
type Error struct {
	msg Msg
	err error
}

// NewError makes an Error from a message; a %w in key is not supported, pass
// a wrapped error with Wrap
func NewError(key string, args ...any) *Error { return &Error{msg: M(key, args...)} }

// ErrorOf makes an Error of a message
func ErrorOf(m Msg) *Error { return &Error{msg: m} }

// Wrap makes an Error that unwraps to err
func Wrap(err error, key string, args ...any) *Error {
	return &Error{msg: M(key, args...), err: err}
}

func (e *Error) Error() string { return e.msg.English() }

// Unwrap returns the wrapped error
func (e *Error) Unwrap() error { return e.err }

// Msg returns the message of the error
func (e *Error) Msg() Msg { return e.msg }

// Localize returns err's text in the current language: an Error is
// translated, also behind wrappers that add no text of their own; any other
// error keeps its text
func Localize(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Error() == err.Error() {
		return e.msg.String()
	}
	return err.Error()
}

// renderArgs replaces Msg arguments with their text in l, and *Error
// arguments with an error whose text is in l, so %w still wraps them
func renderArgs(args []any, l Lang) []any {
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case Msg:
			out[i] = v.render(l)
		case *Error:
			out[i] = localizedError{v, l}
		default:
			out[i] = a
		}
	}
	return out
}

// localizedError shows an Error in one language and unwraps to it
type localizedError struct {
	err  *Error
	lang Lang
}

func (e localizedError) Error() string { return e.err.msg.render(e.lang) }
func (e localizedError) Unwrap() error { return e.err }

func (m Msg) render(l Lang) string {
	if l == EN || m.verbatim {
		return m.English()
	}
	f := m.key
	if t, ok := lookup(m.key, 1); ok {
		f = t
	}
	return fmt.Sprintf(f, renderArgs(m.args, l)...)
}

// localizeArgs renders Msg and *Error arguments in the current language
func localizeArgs(args []any) []any { return renderArgs(args, current) }
