package cmd

import (
	"io"
	"os"
)

// ioStreams is where a command reads input and writes output; commands take it
// instead of using os.Stdin/os.Stdout/os.Stderr so tests can supply buffers
type ioStreams struct {
	in     io.Reader
	out    io.Writer
	errOut io.Writer
	// prompt reads the answers of every question of a run from in, so a
	// second question gets the line after the first one's; nil gives each
	// question a reader of its own
	prompt *prompter
	// holdProblems leaves the books' problems out of what a commit prints,
	// for a walk that prints them once at its end
	holdProblems bool
}

// stdStreams returns the process's standard streams
func stdStreams() ioStreams {
	return withPrompter(ioStreams{in: os.Stdin, out: os.Stdout, errOut: os.Stderr})
}

// withPrompter gives s one prompter for all its questions; s is passed by
// value, so it is set before any copy is made
func withPrompter(s ioStreams) ioStreams {
	s.prompt = newPrompter(s.in, s.out)
	return s
}

// prompts returns the prompter of the run, or a new one reading in
func (s ioStreams) prompts() *prompter {
	if s.prompt != nil {
		return s.prompt
	}
	return newPrompter(s.in, s.out)
}
