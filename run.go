package linkpreview

import (
	"fmt"
	"io"
	"strings"
)

// Version is the version link-preview reports.
const Version = "0.1.0"

// Exit statuses of Run.
const (
	ExitOK         = 0 // The page was read. Missing tags are warnings, not failures.
	ExitUnreadable = 1 // The page could not be read.
	ExitUsage      = 2 // Usage error, such as a missing argument or an unknown flag.
)

const usage = `Usage: link-preview [--json] URL|FILE

link-preview reads a page's link preview tags. It never runs JavaScript.

Arguments:
  URL|FILE       An http:// or https:// URL, or the path of a local HTML file

Options:
  --json         Print the report as JSON
  -h, --help     Print this help
  -V, --version  Print the version
`

// Run runs the command with args (without the program name), writing the report to stdout and
// errors to stderr, and returns its exit status: 0 when the page was read, 1 when it could not
// be, 2 for a usage error.
func Run(args []string, stdout, stderr io.Writer) int {
	jsonOut := false
	var sources []string
	flags := true
	for _, a := range args {
		switch {
		case flags && a == "--":
			flags = false
		case flags && a == "--json":
			jsonOut = true
		case flags && (a == "-h" || a == "--help"):
			return write(stdout, usage)
		case flags && (a == "-V" || a == "--version"):
			return write(stdout, "link-preview "+Version+"\n")
		case flags && strings.HasPrefix(a, "-") && a != "-":
			return usageError(stderr, "unknown flag "+a)
		default:
			sources = append(sources, a)
		}
	}
	switch {
	case len(sources) == 0:
		return usageError(stderr, "missing URL|FILE")
	case len(sources) > 1:
		return usageError(stderr, "unexpected argument "+sources[1])
	}
	source := sources[0]

	doc, err := ReadSource(source)
	if err != nil {
		msg := CleanText(err.Error())
		if jsonOut {
			write(stdout, RenderJSONError(source, msg))
		} else {
			fmt.Fprintf(stderr, "link-preview: %s\n", msg)
		}
		return ExitUnreadable
	}
	r := BuildReport(doc)
	if jsonOut {
		return write(stdout, RenderJSON(r))
	}
	return write(stdout, RenderText(r))
}

// write writes s and returns ExitOK, or ExitUnreadable when stdout is gone, as in
// `link-preview URL | head`. A closed pipe is not worth a message.
func write(w io.Writer, s string) int {
	if _, err := io.WriteString(w, s); err != nil {
		return ExitUnreadable
	}
	return ExitOK
}

func usageError(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "link-preview: %s\n\n%s", msg, usage)
	return ExitUsage
}
