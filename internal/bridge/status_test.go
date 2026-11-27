package bridge

import (
	"testing"
)

func TestQuietStatusTurnsNotifyingReportsIntoIdleOnes(t *testing.T) {
	cases := map[string]struct {
		output string
		quiet  string
	}{
		"blocked on a permission": {
			"a\x1b]7501;state=blocked:app=claude-code:kind=permission:msg=QWxsb3c/\x1b\\b",
			"a\x1b]7501;state=idle:app=claude-code\x1b\\b",
		},
		"clearing a record":                 {"\x1b]7501;state=clear:id=job/2\x1b\\", "\x1b]7501;state=clear:id=job/2\x1b\\"},
		"done with spaces around the state": {"\x1b]7501; state = done :app=cargo\x1b\\", "\x1b]7501;state=idle:app=cargo\x1b\\"},
		"done, ended by a bell":             {"\x1b]7501;state=done:app=claude-code:id=7:title=VGFzaw==\x07", "\x1b]7501;state=idle:app=claude-code:id=7:title=VGFzaw==\x07"},
		"failed":                            {"\x1b]7501;state=error:app=cargo:msg=Ym9vbQ==\x1b\\", "\x1b]7501;state=idle:app=cargo\x1b\\"},
		"feature query":                     {"\x1b]7501;?\x1b\\", "\x1b]7501;?\x1b\\"},
		"other escape sequences":            {"\x1b]0;title\x07\x1b[31mred", "\x1b]0;title\x07\x1b[31mred"},
		"working with progress":             {"\x1b]7501;state=working:app=claude-code:progress=40\x1b\\", "\x1b]7501;state=working:app=claude-code:progress=40\x1b\\"},
	}

	for name, c := range cases {
		var status QuietStatus

		if quiet := string(status.Write([]byte(c.output))); quiet != c.quiet {
			t.Errorf("%s: got %q, want %q", name, quiet, c.quiet)
		}
	}
}

func TestQuietStatusJoinsReportsCutAcrossChunks(t *testing.T) {
	var status QuietStatus

	output := "x\x1b]7501;state=done:app=claude-code\x1b\\y"

	var quiet []byte

	for i := 0; i < len(output); i++ {
		quiet = append(quiet, status.Write([]byte{output[i]})...)
	}

	if string(quiet) != "x\x1b]7501;state=idle:app=claude-code\x1b\\y" {
		t.Fatalf("got %q", quiet)
	}
}
