package bridge

import (
	"strings"
	"testing"
)

func TestDropReportsRemovesQueryRepliesAndKeepsKeys(t *testing.T) {
	cases := map[string]struct {
		input string
		kept  string
	}{
		"arrow keys and text":         {"a\x1b[A\x1b[1;5Cb\r", "a\x1b[A\x1b[1;5Cb\r"},
		"background color reply":      {"x\x1b]11;rgb:1e1e/1e1e/1e1e\x1b\\y", "xy"},
		"color reply ended by bell":   {"\x1b]10;rgb:ffff/ffff/ffff\x07z", "z"},
		"cursor position reply":       {"\x1b[24;80Rq", "q"},
		"device attributes reply":     {"\x1b[?62;22cq", "q"},
		"escape key alone":            {"\x1b", "\x1b"},
		"focus events":                {"\x1b[I\x1b[O", "\x1b[I\x1b[O"},
		"kitty key event":             {"\x1b[97;5u", "\x1b[97;5u"},
		"kitty keyboard flags reply":  {"\x1b[?1u", ""},
		"mode report":                 {"\x1b[?2026;2$y", ""},
		"modified F3 key":             {"\x1b[1;2R", "\x1b[1;2R"},
		"secondary device attributes": {"\x1b[>0;276;0c", ""},
		"terminal version reply":      {"\x1bP>|xterm.js(5.5.0)\x1b\\k", "k"},
		"window size reply":           {"\x1b[8;40;120t", ""},
	}

	for name, c := range cases {
		kept, held := DropReports([]byte(c.input))

		if string(kept) != c.kept || len(held) != 0 {
			t.Errorf("%s: got %q and held %q, want %q", name, kept, held, c.kept)
		}
	}
}

func TestDropReportsHoldsBackAReplyCutOffAtTheEndUntilItEnds(t *testing.T) {
	kept, held := DropReports([]byte("a\x1b]11;rgb:1e1e/1e1e"))

	if string(kept) != "a" || string(held) != "\x1b]11;rgb:1e1e/1e1e" {
		t.Fatalf("got %q and held %q", kept, held)
	}

	kept, held = DropReports(append(held, "/1e1e\x07b"...))

	if string(kept) != "b" || len(held) != 0 {
		t.Fatalf("got %q and held %q", kept, held)
	}
}

func TestDropReportsPassesAltKeysThatStartLikeAReply(t *testing.T) {
	for _, key := range []string{"\x1b]", "\x1bP"} {
		if kept, held := DropReports([]byte(key)); string(kept) != key || len(held) != 0 {
			t.Errorf("%q: got %q and held %q", key, kept, held)
		}
	}
}

func TestDropReportsLetsGoOfAnUnendedReplyPastTheLongestReply(t *testing.T) {
	long := "\x1b]11;" + strings.Repeat("x", 4096)

	if kept, held := DropReports([]byte(long)); string(kept) != long || len(held) != 0 {
		t.Fatalf("got %d bytes and held %d", len(kept), len(held))
	}
}

func TestSplitUTF8HoldsBackACharacterCutOffAtTheEnd(t *testing.T) {
	whole, rest := SplitUTF8([]byte("héllo €\xe2\x82"))

	if string(whole) != "héllo €" || string(rest) != "\xe2\x82" {
		t.Fatalf("got %q and %q", whole, rest)
	}

	whole, rest = SplitUTF8([]byte("done €"))

	if string(whole) != "done €" || len(rest) != 0 {
		t.Fatalf("got %q and %q", whole, rest)
	}
}
