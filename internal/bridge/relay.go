package bridge

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/term"
)

// Relay runs program on a terminal of its own and passes everything between it and this one, with its status reports
// quieted. It returns the program's exit status.
//
// The program can't write to Rex's terminal directly, because Rex would see its status reports first.
func Relay(program *exec.Cmd) (int, error) {
	terminal, err := pty.StartWithSize(program, outerSize())
	if err != nil {
		return 127, err
	}

	defer terminal.Close()

	if state, err := term.MakeRaw(int(os.Stdin.Fd())); err == nil {
		defer term.Restore(int(os.Stdin.Fd()), state)
	}

	go forwardSignals(program, terminal)
	go io.Copy(terminal, os.Stdin)

	relayOutput(terminal)

	return exitStatus(program.Wait())
}

// relayOutput copies the program's output to this terminal, quieting its status reports, until the program is gone.
func relayOutput(terminal *os.File) {
	var status QuietStatus

	buffer := make([]byte, 32*1024)

	for {
		n, err := terminal.Read(buffer)

		if n > 0 {
			os.Stdout.Write(status.Write(buffer[:n]))
		}

		if err != nil {
			return
		}
	}
}

// forwardSignals keeps the program's terminal at this terminal's size, and passes a hangup on to the program.
func forwardSignals(program *exec.Cmd, terminal *os.File) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGWINCH, syscall.SIGHUP, syscall.SIGTERM)

	for sig := range signals {
		if sig == syscall.SIGWINCH {
			pty.Setsize(terminal, outerSize())

			continue
		}

		program.Process.Signal(sig)
	}
}

// outerSize returns the size of the terminal this process runs on.
func outerSize() *pty.Winsize {
	size, err := pty.GetsizeFull(os.Stdin)
	if err != nil {
		return &pty.Winsize{Rows: 24, Cols: 80}
	}

	return size
}

// exitStatus turns how the program ended into an exit status, as a shell reports it.
func exitStatus(err error) (int, error) {
	var exit *exec.ExitError

	if !errors.As(err, &exit) {
		return 0, err
	}

	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal()), nil
	}

	return exit.ExitCode(), nil
}
