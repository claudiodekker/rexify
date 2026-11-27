package rex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSocketPathFollowsTheServerAddressRexGivesItsTerminals(t *testing.T) {
	t.Setenv("REX_SERVER", "unix:///Users/sam/Library/Application%20Support/rex/other.sock")

	if path := SocketPath(); path != "/Users/sam/Library/Application Support/rex/other.sock" {
		t.Fatalf("got [%s]", path)
	}
}

func TestSocketPathFallsBackToTheLocalServerOutsideRex(t *testing.T) {
	t.Setenv("REX_SERVER", "")

	home, _ := os.UserHomeDir()
	want := filepath.Join(home, "Library", "Application Support", "rex", "server.sock")

	if path := SocketPath(); path != want {
		t.Fatalf("got [%s], want [%s]", path, want)
	}
}
