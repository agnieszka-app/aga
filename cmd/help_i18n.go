package cmd

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// localizeHelp translates the help of every command: Short, Long and flag
// usages, the help and completion commands cobra adds, and the usage layout.
// Examples are commands: they are not translated, but written for the user's
// shell. It runs once, after the language is known and before cobra parses
// the command line.
func localizeHelp(root *cobra.Command) {
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	root.SetUsageFunc(localizedUsage)
	root.SetHelpFunc(localizedHelp)
	walkCommands(root, func(c *cobra.Command) {
		c.InitDefaultHelpFlag()
		c.Short = i18n.T(original(c, "short", c.Short))
		c.Long = i18n.T(original(c, "long", c.Long))
		c.Example = userShell.examples(original(c, "example", c.Example))
		translate := func(f *pflag.Flag) {
			if f.Name == "help" {
				f.Usage = i18n.Sprintf("help for %s", c.Name())
				return
			}
			f.Usage = i18n.T(originalUsage(f))
		}
		c.LocalFlags().VisitAll(translate)
		c.PersistentFlags().VisitAll(translate)
	})
}

// annotation keys keeping the English help texts, so localizeHelp can run
// again in another language
const helpAnnotation = "aga-i18n-"

// original returns the English text of a command field, remembering it the
// first time
func original(c *cobra.Command, field, current string) string {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	key := helpAnnotation + field
	if s, ok := c.Annotations[key]; ok {
		return s
	}
	c.Annotations[key] = current
	return current
}

// originalUsage does the same for a flag's usage
func originalUsage(f *pflag.Flag) string {
	if f.Annotations == nil {
		f.Annotations = map[string][]string{}
	}
	if s, ok := f.Annotations[helpAnnotation+"usage"]; ok {
		return s[0]
	}
	f.Annotations[helpAnnotation+"usage"] = []string{f.Usage}
	return f.Usage
}

func walkCommands(c *cobra.Command, fn func(*cobra.Command)) {
	fn(c)
	for _, sub := range c.Commands() {
		walkCommands(sub, fn)
	}
}

// localizedHelp prints a command's help the way cobra 1.10's default does,
// its long text then its usage, writing straight to the command's output so
// a terminal gets colour (cobra's template renders the usage into a buffer)
func localizedHelp(c *cobra.Command, _ []string) {
	w := c.OutOrStdout()
	text := c.Long
	if text == "" {
		text = c.Short
	}
	if text = strings.TrimRightFunc(text, unicode.IsSpace); text != "" {
		fmt.Fprintln(w, text)
		fmt.Fprintln(w)
	}
	if c.Runnable() || c.HasSubCommands() {
		writeUsage(w, cli.PainterFor(w), c)
	}
}

// localizedUsage prints the usage the way cobra 1.10's default does, with its
// headings translated (aga uses no command groups)
func localizedUsage(c *cobra.Command) error {
	w := c.OutOrStderr()
	writeUsage(w, cli.PainterFor(w), c)
	return nil
}

// writeUsage writes the usage painted by p: headings bold blue, the usage
// lines and examples as commands, subcommand names green, flag names cyan
func writeUsage(w io.Writer, p cli.Painter, c *cobra.Command) {
	heading := func(s string) { fmt.Fprint(w, p.Heading(s)) }
	heading(i18n.Sprintf("Usage:"))
	if c.Runnable() {
		fmt.Fprintf(w, "\n  %s", paintCommand(p, c.UseLine()))
	}
	if c.HasAvailableSubCommands() {
		fmt.Fprint(w, i18n.Sprintf("\n  %s [command]", paintCommand(p, c.CommandPath())))
	}
	if len(c.Aliases) > 0 {
		heading(i18n.Sprintf("\n\nAliases:\n"))
		fmt.Fprintf(w, "  %s", c.NameAndAliases())
	}
	if c.HasExample() {
		heading(i18n.Sprintf("\n\nExamples:\n"))
		lines := strings.Split(c.Example, "\n")
		for i, l := range lines {
			lines[i] = paintCommand(p, l)
		}
		fmt.Fprint(w, strings.Join(lines, "\n"))
	}
	if c.HasAvailableSubCommands() {
		heading(i18n.Sprintf("\n\nAvailable Commands:"))
		for _, sub := range c.Commands() {
			if sub.IsAvailableCommand() || sub.Name() == "help" {
				// padded outside the colour
				pad := strings.Repeat(" ", max(0, sub.NamePadding()-len(sub.Name())))
				fmt.Fprintf(w, "\n  %s%s %s", p.Program(sub.Name()), pad, sub.Short)
			}
		}
	}
	if c.HasAvailableLocalFlags() {
		heading(i18n.Sprintf("\n\nFlags:\n"))
		fmt.Fprint(w, paintFlagUsages(p, strings.TrimRight(c.LocalFlags().FlagUsages(), " \t\n")))
	}
	if c.HasAvailableInheritedFlags() {
		heading(i18n.Sprintf("\n\nGlobal Flags:\n"))
		fmt.Fprint(w, paintFlagUsages(p, strings.TrimRight(c.InheritedFlags().FlagUsages(), " \t\n")))
	}
	if c.HasHelpSubCommands() {
		heading(i18n.Sprintf("\n\nAdditional help topics:"))
		for _, sub := range c.Commands() {
			if sub.IsAdditionalHelpTopicCommand() {
				pad := strings.Repeat(" ", max(0, sub.CommandPathPadding()-len(sub.CommandPath())))
				fmt.Fprintf(w, "\n  %s%s %s", paintCommand(p, sub.CommandPath()), pad, sub.Short)
			}
		}
	}
	if c.HasAvailableSubCommands() {
		i18n.Fprintf(w, "\n\nUse \"%s [command] --help\" for more information about a command.", c.CommandPath())
	}
	fmt.Fprintln(w)
}

// flagName is the start of a flag's line in pflag's flag usages: two spaces,
// then -s, --name or four spaces and --name; a wrapped line of a usage text
// is indented further and does not match
var flagName = regexp.MustCompile(`^  (?:(-\w), |    )(--[\w-]+)`)

// paintFlagUsages paints the flag names that open the lines of pflag's flag
// usages; the types, the texts and their wrapped lines stay plain
func paintFlagUsages(p cli.Painter, usages string) string {
	lines := strings.Split(usages, "\n")
	for i, l := range lines {
		m := flagName.FindStringSubmatchIndex(l)
		if m == nil {
			continue
		}
		var b strings.Builder
		b.WriteString("  ")
		if m[2] >= 0 {
			// "-s, ": the letter painted, the comma and the space not
			b.WriteString(p.Flag(l[m[2]:m[3]]) + ", ")
		} else {
			b.WriteString("    ")
		}
		b.WriteString(p.Flag(l[m[4]:m[5]]) + l[m[5]:])
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}
