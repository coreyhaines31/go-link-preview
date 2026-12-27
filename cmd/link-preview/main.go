// Command link-preview prints the title, description, canonical URL, Open Graph and Twitter card
// tags of a web page or a local HTML file, the share preview most apps will build from them,
// and anything missing. It never runs the page's JavaScript.
//
// Usage:
//
//	link-preview [--json] URL|FILE
package main

import (
	"os"
	"os/signal"
	"syscall"

	linkpreview "github.com/coreyhaines31/go-link-preview"
)

func main() {
	// Turn a closed stdout pipe into a write error, which exits 1, instead of a SIGPIPE.
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(linkpreview.Run(os.Args[1:], os.Stdout, os.Stderr))
}
