package scan

import (
	"errors"
	"fmt"
	"io"

	"github.com/agnieszka-app/aga/internal/i18n"
)

func Fixture(w io.Writer, name string) error {
	i18n.Fprintf(w, "hello %s\n", name)
	_ = i18n.T("plain text")
	_ = i18n.M("message %d", 1)
	_ = i18n.N("%d file(s)", 2, 2)
	_ = i18n.Sprintf(name)             // dynamic key
	fmt.Fprintf(w, "%s\n", name)       // no letters: fine
	fmt.Fprintf(w, "unwrapped text\n") // reverse check catches this
	_ = errors.New("unwrapped error")  // and this
	return i18n.Errorf("save %s: %w", name, io.EOF)
}
