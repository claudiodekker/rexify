package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// LaunchCommand is the hidden subcommand that starts the program inside the Rex block.
const LaunchCommand = "__launch"

// handoffTimeout is how long the launcher waits for the bridge to hand over the environment.
const handoffTimeout = 30 * time.Second

// handoff is what the bridge passes to the launcher inside the block.
type handoff struct {
	// Env is the calling terminal's environment.
	Env []string `json:"env"`

	// Quiet keeps Rex from notifying about the program.
	Quiet bool `json:"quiet"`
}

// newHandoffPath returns a path in a new private directory where the bridge will write the handoff.
func newHandoffPath() (string, error) {
	dir, err := os.MkdirTemp("", "rexify-")
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "handoff.json"), nil
}

// writeHandoff writes the handoff where the launcher waits for it, all at once.
func writeHandoff(path string, given handoff) error {
	data, err := json.Marshal(given)
	if err != nil {
		return err
	}

	partial := path + ".partial"

	if err := os.WriteFile(partial, data, 0o600); err != nil {
		return err
	}

	return os.Rename(partial, path)
}

// Launch waits for the handoff at path, then runs the program in the calling environment and returns its exit status.
//
// A quiet program is relayed, so its status reports are quieted on the way. Any other runs in place of the launcher.
//
// The bridge writes the handoff only once it is reading the block's output, so nothing the program prints is lost.
func Launch(path string, command []string) (int, error) {
	if len(command) == 0 {
		return 127, errors.New("rexify: no command to launch")
	}

	given, err := awaitHandoff(path)
	if err != nil {
		return 127, err
	}

	env := withRexVariables(given.Env, os.Environ())

	program, err := lookPath(command[0], env)
	if err != nil {
		return 127, err
	}

	if given.Quiet {
		return Relay(&exec.Cmd{Path: program, Args: command, Env: env})
	}

	return 127, syscall.Exec(program, command, env)
}

// Exec replaces this process with command, run here instead of in Rex.
func Exec(command []string) error {
	program, err := lookPath(command[0], os.Environ())
	if err != nil {
		return err
	}

	return syscall.Exec(program, command, os.Environ())
}

// awaitHandoff reads and removes the handoff at path once the bridge has written it.
func awaitHandoff(path string) (handoff, error) {
	var given handoff

	deadline := time.Now().Add(handoffTimeout)

	for {
		data, err := os.ReadFile(path)

		if err == nil {
			os.Remove(path)
			os.Remove(filepath.Dir(path))

			return given, json.Unmarshal(data, &given)
		}

		if time.Now().After(deadline) {
			return given, fmt.Errorf("rexify: no handoff arrived at [%s]", path)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// withRexVariables adds the REX_ variables of the block's own environment to env, so programs in it can find Rex.
func withRexVariables(env, block []string) []string {
	var merged []string

	for _, variable := range env {
		if !strings.HasPrefix(variable, "REX_") {
			merged = append(merged, variable)
		}
	}

	for _, variable := range block {
		if strings.HasPrefix(variable, "REX_") {
			merged = append(merged, variable)
		}
	}

	return merged
}

// lookPath finds program on the PATH of env rather than of this process.
func lookPath(program string, env []string) (string, error) {
	if strings.Contains(program, "/") {
		return program, nil
	}

	for _, variable := range env {
		if path, found := strings.CutPrefix(variable, "PATH="); found {
			os.Setenv("PATH", path)
		}
	}

	return exec.LookPath(program)
}
