package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/claudiodekker/rexify/internal/rex"
	"github.com/creack/pty"
)

// testSession names the Rex session the tests run their programs in, so they keep out of the sessions in use.
var testSession = "rexify-test-" + strconv.Itoa(os.Getpid())

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

func TestTheProgramRunsInRexWithTheCallersEnvironmentSizeInputAndExitStatus(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	script := `echo "given=$REXIFY_TEST in=$(pwd) rex=${REX_BLOCK:+yes} size=$(stty size)"; read line; echo "typed=[$line]"; exit 42`
	command := exec.Command(build(t), "--session", testSession, "sh", "-c", script)
	command.Dir = t.TempDir()
	command.Env = append(os.Environ(), "REXIFY_TEST=from the caller")

	terminal, err := pty.StartWithSize(command, &pty.Winsize{Rows: 31, Cols: 97})
	if err != nil {
		t.Fatal(err)
	}

	defer terminal.Close()

	var output bytes.Buffer
	done := make(chan struct{})

	go func() {
		io.Copy(&output, terminal)
		close(done)
	}()

	time.Sleep(2 * time.Second)
	terminal.WriteString("héllo\r")

	err = command.Wait()
	<-done

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("got %v, want exit status 42, output %q", err, output.String())
	}

	dir, _ := filepath.EvalSymlinks(command.Dir)

	for _, want := range []string{"given=from the caller in=" + dir + " rex=yes size=31 97", "typed=[héllo]"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("got output %q, want it to contain %q", output.String(), want)
		}
	}
}

func TestHangingUpTheCallingTerminalEndsTheProgramInRex(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	command := exec.Command(build(t), "--session", testSession, "sh", "-c", `echo "pid=$$"; exec sleep 60`)

	terminal, err := pty.Start(command)
	if err != nil {
		t.Fatal(err)
	}

	defer terminal.Close()

	pid, _ := strconv.Atoi(readLine(t, terminal, "pid="))

	command.Process.Signal(syscall.SIGHUP)
	command.Wait()
	time.Sleep(500 * time.Millisecond)

	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("got %v for the program's process [%d], want it gone", err, pid)
	}
}

func TestAProjectsProgramsShareOneTabThatClosesWithTheLast(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	dir := filepath.Join(t.TempDir(), "rexify-tab-test")
	os.Mkdir(dir, 0o700)

	first, firstTerminal := startInRex(t, dir, `echo "ready=yes"; read line`)
	second, secondTerminal := startInRex(t, dir, `echo "ready=yes"; read line`)

	awaitTab(t, "rexify-tab-test", []int{2})

	firstTerminal.WriteString("\r")
	first.Wait()
	awaitTab(t, "rexify-tab-test", []int{1})

	secondTerminal.WriteString("\r")
	second.Wait()
	awaitTab(t, "rexify-tab-test", nil)
	awaitSessionClosed(t)
}

func TestProgramsOfAProjectStartedAtOnceShareOneTab(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	dir := filepath.Join(t.TempDir(), "rexify-burst-test")
	os.Mkdir(dir, 0o700)
	binary := build(t)

	var terminals []*os.File

	for range 4 {
		_, terminal := launchInRex(t, binary, dir, `echo "ready=yes"; read line`)
		terminals = append(terminals, terminal)
	}

	for _, terminal := range terminals {
		readLine(t, terminal, "ready=")
	}

	awaitTab(t, "rexify-burst-test", []int{4})
}

func TestRexifyTellsRexTheVersionItWasBuiltAs(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	startInRex(t, t.TempDir(), `echo "ready=yes"; exec sleep 10`)

	ctx := context.Background()

	client, err := rex.Dial(ctx, rex.SocketPath())
	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	var list struct {
		Clients []struct {
			Info struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"info"`
		} `json:"clients"`
	}

	if err := client.Call(ctx, "client.list", map[string]any{"kinds": []string{"cli"}}, &list); err != nil {
		t.Fatal(err)
	}

	var versions []string

	for _, connected := range list.Clients {
		if connected.Info.Name == "rexify" {
			versions = append(versions, connected.Info.Version)
		}
	}

	if !slices.Contains(versions, testVersion) {
		t.Fatalf("got rexify clients of versions %v, want one of [%s]", versions, testVersion)
	}
}

func TestTheSessionIsNamedAfterTheCallingTerminal(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	terminalName := testSession + "-terminal"
	dir := filepath.Join(t.TempDir(), "rexify-terminal-test")
	os.Mkdir(dir, 0o700)

	command := exec.Command(build(t), "sh", "-c", `echo "ready=yes"; read line`)
	command.Dir = dir
	command.Env = append(os.Environ(), "TERM_PROGRAM="+terminalName)

	readLine(t, startOnTerminal(t, command), "ready=")

	tabs, _ := sessionTabs(t, terminalName)

	if !slices.Equal(tabs["rexify-terminal-test"], []int{1}) {
		t.Fatalf("got tabs %v in the session [%s], want one program in [rexify-terminal-test]", tabs, terminalName)
	}
}

func TestWithoutATerminalNameTheSessionIsNamedRex(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")

	if got := defaultSession(); got != "Rex" {
		t.Fatalf("got session [%s], want [Rex]", got)
	}
}

func TestRexRecordsAProgramThatIsDoneSoItNotifies(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	records := reportDone(t)

	if len(records) != 1 || records[0].State != "done" || records[0].App != "rexify-test" {
		t.Fatalf("got status records %+v, want one done record", records)
	}
}

func TestWhenQuietRexRecordsAProgramThatIsDoneAsIdleSoItDoesNotNotify(t *testing.T) {
	if _, err := os.Stat(rex.SocketPath()); err != nil {
		t.Skip("no Rex server is running on this machine")
	}

	records := reportDone(t, "--quiet")

	if len(records) != 1 || records[0].State != "idle" || records[0].App != "rexify-test" {
		t.Fatalf("got status records %+v, want one idle record", records)
	}
}

func TestWithoutATerminalTheProgramRunsHereWithTheFlagsAfterItLeftToIt(t *testing.T) {
	command := exec.Command(build(t), "--session", testSession, "sh", "-c", `echo "rex=${REX_BLOCK:-none} args=$*"; exit 5`, "sh", "--session")
	command.Env = append(os.Environ(), "REX_BLOCK=")

	output, err := command.Output()

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 5 || string(output) != "rex=none args=--session\n" {
		t.Fatalf("got %v and output %q, want exit status 5 and rex=none args=--session", err, output)
	}
}

// testVersion is the version the tests build rexify as.
const testVersion = "9.8.7-test"

// build compiles rexify into a temporary directory and returns its path.
func build(t *testing.T) string {
	binary := filepath.Join(t.TempDir(), "rexify")

	flags := "-X github.com/claudiodekker/rexify/internal/rex.Version=" + testVersion

	if output, err := exec.Command("go", "build", "-ldflags", flags, "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("building: %v\n%s", err, output)
	}

	return binary
}

// readLine returns what follows label on the first line of output that holds it, giving up after a few seconds.
func readLine(t *testing.T, terminal *os.File, label string) string {
	found := make(chan string, 1)

	go func() {
		scanner := bufio.NewScanner(terminal)

		for scanner.Scan() {
			if _, value, ok := strings.Cut(scanner.Text(), label); ok {
				found <- strings.TrimSpace(value)

				return
			}
		}
	}()

	select {
	case value := <-found:
		return value
	case <-time.After(10 * time.Second):
		t.Fatalf("the program never printed [%s]", label)

		return ""
	}
}

// startInRex starts script through rexify in dir, and returns once it prints that it is ready.
func startInRex(t *testing.T, dir, script string) (*exec.Cmd, *os.File) {
	command, terminal := launchInRex(t, build(t), dir, script)
	readLine(t, terminal, "ready=")

	return command, terminal
}

// launchInRex starts script through the rexify at binary in dir, without waiting for it.
func launchInRex(t *testing.T, binary, dir, script string) (*exec.Cmd, *os.File) {
	command := exec.Command(binary, "--session", testSession, "sh", "-c", script)
	command.Dir = dir

	return command, startOnTerminal(t, command)
}

// startOnTerminal starts command on a terminal of its own, and hangs it up when the test ends.
func startOnTerminal(t *testing.T, command *exec.Cmd) *os.File {
	terminal, err := pty.Start(command)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		command.Process.Signal(syscall.SIGHUP)
		command.Wait()
		terminal.Close()
	})

	return terminal
}

// awaitTab waits until the project's tabs hold these numbers of programs, and fails the test if they don't in time.
func awaitTab(t *testing.T, project string, want []int) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for {
		tabs, _ := sessionTabs(t, testSession)

		if slices.Equal(tabs[project], want) {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("got tabs [%s] with %v programs, want %v", project, tabs[project], want)
		}

		time.Sleep(50 * time.Millisecond)
	}
}

// awaitSessionClosed waits until the session has closed, and fails the test if it doesn't in time.
func awaitSessionClosed(t *testing.T) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for {
		if _, open := sessionTabs(t, testSession); !open {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("the session [%s] is still open after its last program exited", testSession)
		}

		time.Sleep(50 * time.Millisecond)
	}
}

// sessionTabs returns how many programs each tab of the labelled session holds, by tab label, and whether it is open.
func sessionTabs(t *testing.T, label string) (map[string][]int, bool) {
	ctx := context.Background()

	client, err := rex.Dial(ctx, rex.SocketPath())
	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	var list struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}

	if err := client.Call(ctx, "session.list", nil, &list); err != nil {
		t.Fatal(err)
	}

	tabs := map[string][]int{}

	for _, session := range list.Sessions {
		if session.Label != label {
			continue
		}

		var view struct {
			Windows []struct {
				Label  string `json:"label"`
				Layers []struct {
					Blocks []struct{} `json:"blocks"`
				} `json:"layers"`
			} `json:"windows"`
		}

		if err := client.Call(ctx, "session.attach", map[string]string{"session_id": session.SessionID}, nil); err != nil {
			t.Fatal(err)
		}

		if err := client.Call(ctx, "session.view", map[string]string{"session_id": session.SessionID}, &view); err != nil {
			t.Fatal(err)
		}

		for _, window := range view.Windows {
			tabs[window.Label] = append(tabs[window.Label], len(window.Layers[0].Blocks))
		}

		return tabs, true
	}

	return tabs, false
}

// reportDone runs a program through rexify with these flags that reports it is done, and returns what Rex recorded.
func reportDone(t *testing.T, flags ...string) []statusRecord {
	script := `printf '\033]7501;state=done:app=rexify-test\033\\'; echo "block=$REX_BLOCK"; exec sleep 10`
	arguments := append([]string{"--session", testSession}, flags...)
	command := exec.Command(build(t), append(arguments, "sh", "-c", script)...)

	blockID := readLine(t, startOnTerminal(t, command), "block=")
	time.Sleep(300 * time.Millisecond)

	return programStatus(t, blockID)
}

// statusRecord is one status a program reported to Rex.
type statusRecord struct {
	// State is the reported state, such as idle.
	State string `json:"state"`

	// App names the program that reported it.
	App string `json:"app"`
}

// programStatus returns the status records Rex holds for a block of the test session.
func programStatus(t *testing.T, blockID string) []statusRecord {
	ctx := context.Background()

	client, err := rex.Dial(ctx, rex.SocketPath())
	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	var list struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}

	if err := client.Call(ctx, "session.list", nil, &list); err != nil {
		t.Fatal(err)
	}

	var status struct {
		Records []statusRecord `json:"records"`
	}

	for _, session := range list.Sessions {
		if session.Label != testSession {
			continue
		}

		if err := client.Call(ctx, "session.attach", map[string]string{"session_id": session.SessionID}, nil); err != nil {
			t.Fatal(err)
		}

		if err := client.CallBlock(ctx, session.SessionID, blockID, "com.superlogical.terminal.program_status", map[string]any{}, &status); err == nil {
			return status.Records
		}
	}

	t.Fatalf("no block [%s] in the session [%s]", blockID, testSession)

	return nil
}
