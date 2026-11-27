package bridge

import (
	"testing"
)

func TestOutputDropsTheSnapshotAndSplitsOffMessages(t *testing.T) {
	output := NewOutput(42)
	stream := "GHOSTSNP\x00\x01binary\x1b_rex1;42;{\"type\":\"resize\",\"cols\":91,\"rows\":17}\x1b\\" +
		"hello\x1b[31m red\x1b_rex1;42;{\"type\":\"child_exited\",\"exit_code\":3}\x1b\\"

	text, messages := output.Write([]byte(stream))

	if string(text) != "hello\x1b[31m red" {
		t.Fatalf("got output %q", text)
	}

	if len(messages) != 2 || messages[0].Type != "resize" || messages[1].ExitCode != 3 {
		t.Fatalf("got messages %+v", messages)
	}
}

func TestOutputJoinsMessagesCutAcrossChunks(t *testing.T) {
	output := NewOutput(7)
	stream := "\x1b_rex1;7;{\"type\":\"resize\"}\x1b\\ab\x1b_rex1;7;{\"type\":\"child_exited\",\"exit_code\":129}\x1b\\cd"

	var text []byte
	var messages []Message

	for i := 0; i < len(stream); i++ {
		chunk, completed := output.Write([]byte{stream[i]})
		text = append(text, chunk...)
		messages = append(messages, completed...)
	}

	if string(text) != "abcd" {
		t.Fatalf("got output %q", text)
	}

	if len(messages) != 2 || messages[1].Type != "child_exited" || messages[1].ExitCode != 129 {
		t.Fatalf("got messages %+v", messages)
	}
}

func TestOutputPassesLookalikesAProgramPrinted(t *testing.T) {
	output := NewOutput(7)
	output.Write([]byte("\x1b_rex1;7;{\"type\":\"resize\"}\x1b\\"))

	text, messages := output.Write([]byte("\x1b_rex1;8;{\"type\":\"child_exited\"}\x1b\\"))

	if string(text) != "\x1b_rex1;8;{\"type\":\"child_exited\"}\x1b\\" || len(messages) != 0 {
		t.Fatalf("got output %q and messages %+v", text, messages)
	}
}
