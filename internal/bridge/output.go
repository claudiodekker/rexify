package bridge

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// Message is one of Rex's own messages inside a terminal stream, such as resize or child_exited.
type Message struct {
	// Type names the message.
	Type string `json:"type"`

	// ExitCode is the program's exit status, for child_exited.
	ExitCode int `json:"exit_code"`
}

// Output splits a terminal stream into the program's output and Rex's messages.
//
// A stream opens with a binary snapshot of the screen, which a plain terminal can't draw. Output drops it: the
// snapshot ends where the first Rex message, a resize, begins.
type Output struct {
	// prefix starts every Rex message of this stream: ESC _ rex1;<nonce>;
	prefix []byte

	// pending holds bytes that may be the start of a message cut off at the end of a chunk.
	pending []byte

	// snapshotDone records that the first message has passed, so the snapshot is behind.
	snapshotDone bool
}

// terminator ends an APC sequence.
var terminator = []byte("\x1b\\")

// NewOutput returns an Output for a stream whose messages carry nonce.
func NewOutput(nonce uint64) *Output {
	prefix := "\x1b_rex1;" + strconv.FormatUint(nonce, 10) + ";"

	return &Output{prefix: []byte(prefix)}
}

// Write takes the next chunk of the stream and returns the program output in it and the messages it completed.
func (o *Output) Write(chunk []byte) ([]byte, []Message) {
	data := append(o.pending, chunk...)
	o.pending = nil

	var output []byte
	var messages []Message

	for len(data) > 0 {
		start := bytes.Index(data, o.prefix)

		if start < 0 {
			keep := partialSuffix(data, o.prefix)
			output = o.pass(output, data[:len(data)-keep])
			o.pending = append([]byte(nil), data[len(data)-keep:]...)

			break
		}

		output = o.pass(output, data[:start])

		body := data[start+len(o.prefix):]
		end := bytes.Index(body, terminator)

		if end < 0 {
			o.pending = append([]byte(nil), data[start:]...)

			break
		}

		var message Message
		if json.Unmarshal(body[:end], &message) == nil {
			messages = append(messages, message)
		}

		o.snapshotDone = true
		data = body[end+len(terminator):]
	}

	return output, messages
}

// pass appends program output, unless it is still part of the opening snapshot.
func (o *Output) pass(output, data []byte) []byte {
	if !o.snapshotDone {
		return output
	}

	return append(output, data...)
}

// partialSuffix returns how many bytes at the end of data could begin prefix.
func partialSuffix(data, prefix []byte) int {
	longest := min(len(data), len(prefix)-1)

	for n := longest; n > 0; n-- {
		if bytes.HasSuffix(data, prefix[:n]) {
			return n
		}
	}

	return 0
}
