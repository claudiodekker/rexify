package bridge

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTheProjectIsTheRepositoryEvenFromAWorktree(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Tide Tables")
	bare := filepath.Join(root, "Lantern.git")
	worktree := filepath.Join(root, "elsewhere", "quiet-heron")
	plain := filepath.Join(root, "loose-notes")

	git(t, "init", "-q", project)
	git(t, "init", "-q", "--bare", bare)
	git(t, "-C", project, "commit", "-q", "--allow-empty", "-m", "start")
	git(t, "-C", project, "worktree", "add", "-q", worktree)
	os.Mkdir(filepath.Join(project, "internal"), 0o700)
	os.Mkdir(plain, 0o700)

	projects := map[string]string{
		project:                            "Tide Tables",
		filepath.Join(project, "internal"): "Tide Tables",
		bare:                               "Lantern",
		worktree:                           "Tide Tables",
		plain:                              "loose-notes",
	}

	for dir, want := range projects {
		if got := projectName(dir); got != want {
			t.Errorf("[%s]: got [%s], want [%s]", dir, got, want)
		}
	}
}

// git runs git with args, and fails the test if git fails.
func git(t *testing.T, args ...string) {
	t.Helper()

	command := exec.Command("git", args...)
	command.Env = append(
		os.Environ(),
		"GIT_AUTHOR_NAME=t",
		"GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@example.com",
	)

	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}
