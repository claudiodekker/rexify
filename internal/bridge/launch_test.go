package bridge

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheLauncherRemovesOnlyItsHandoffAndLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "handoff.json")
	neighbour := filepath.Join(dir, "notes.txt")

	os.WriteFile(neighbour, []byte("keep"), 0o600)

	if err := writeHandoff(path, handoff{Env: []string{"A=1"}}); err != nil {
		t.Fatal(err)
	}

	given, err := awaitHandoff(path)

	if err != nil || len(given.Env) != 1 || given.Env[0] != "A=1" {
		t.Fatalf("got %+v and %v", given, err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the handoff is still there: %v", err)
	}

	if _, err := os.Stat(neighbour); err != nil {
		t.Errorf("the neighbouring file is gone: %v", err)
	}
}
