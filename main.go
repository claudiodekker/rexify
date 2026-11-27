// Command rexify runs a program in a Rex session, in its project's tab, and shows and drives it from this terminal.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/claudiodekker/rexify/internal/bridge"
	"golang.org/x/term"
)

// main runs the bridge, or the launcher when Rex starts it inside the new tab.
//
// Without a terminal on both ends, such as for a version check, the program runs here directly.
func main() {
	if len(os.Args) > 2 && os.Args[1] == bridge.LaunchCommand {
		status, err := bridge.Launch(os.Args[2], os.Args[3:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}

		os.Exit(status)
	}

	options, command := parseArguments(os.Args[1:])

	if !isInteractive() {
		err := bridge.Exec(command)
		fmt.Fprintln(os.Stderr, err)
		os.Exit(127)
	}

	status, err := bridge.Run(command, options)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}

	os.Exit(status)
}

// parseArguments returns the options the flags choose, and the program to run with its arguments.
//
// The flags end at the first argument that isn't one, so everything after it goes to the program.
func parseArguments(arguments []string) (bridge.Options, []string) {
	flags := flag.NewFlagSet("rexify", flag.ExitOnError)

	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: rexify [--quiet] [--session NAME] PROGRAM [ARGS...]")
		flags.PrintDefaults()
	}

	var options bridge.Options

	flags.BoolVar(&options.Quiet, "quiet", false, "keep Rex from notifying when the program is blocked, failed or done")
	flags.StringVar(&options.Session, "session", defaultSession(), "the Rex session to run the program in")
	flags.Parse(arguments)

	if flags.NArg() == 0 {
		flags.Usage()
		os.Exit(2)
	}

	return options, flags.Args()
}

// defaultSession returns the name of the terminal rexify runs in, which names its Rex session unless a flag does.
func defaultSession() string {
	if name := os.Getenv("TERM_PROGRAM"); name != "" {
		return name
	}

	return "Rex"
}

// isInteractive determines if this process reads from and writes to a terminal.
func isInteractive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}
