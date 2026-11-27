package bridge

import (
	"bytes"
	"strings"
)

// statusPrefix starts a program status report: OSC 7501.
var statusPrefix = []byte("\x1b]7501;")

// statusLimit is the longest status report the protocol allows, in bytes.
const statusLimit = 4096

// QuietStatus rewrites the status reports a program writes, so that Rex shows its tab as busy or at rest but never
// notifies about it.
//
// Rex notifies when a program reports that it is blocked, failed or done. Those reports become idle, which Rex shows
// without a notification. It suits a calling terminal that notifies about the program itself.
type QuietStatus struct {
	// pending holds the start of a report cut off at the end of a chunk.
	pending []byte
}

// Write takes the next chunk of program output and returns it with its status reports quieted.
func (q *QuietStatus) Write(chunk []byte) []byte {
	data := append(q.pending, chunk...)
	q.pending = nil

	var output []byte

	for len(data) > 0 {
		start := bytes.Index(data, statusPrefix)

		if start < 0 {
			keep := partialSuffix(data, statusPrefix)
			output = append(output, data[:len(data)-keep]...)
			q.pending = append([]byte(nil), data[len(data)-keep:]...)

			break
		}

		output = append(output, data[:start]...)
		data = data[start:]

		end, terminator := statusEnd(data)

		if end < 0 && len(data) < statusLimit {
			q.pending = append([]byte(nil), data...)

			break
		}

		if end < 0 {
			output = append(output, data...)

			break
		}

		pairs := string(data[len(statusPrefix):end])
		output = append(output, statusPrefix...)
		output = append(output, quiet(pairs)...)
		output = append(output, terminator...)
		data = data[end+len(terminator):]
	}

	return output
}

// statusEnd returns where the report at the start of data ends and its terminator, or -1 if it hasn't ended yet.
func statusEnd(data []byte) (int, []byte) {
	for i := len(statusPrefix); i < len(data); i++ {
		if data[i] == 0x07 {
			return i, data[i : i+1]
		}

		if data[i] == 0x1b && i+1 < len(data) && data[i+1] == '\\' {
			return i, data[i : i+2]
		}
	}

	return -1, nil
}

// quiet turns the pairs of a report into an idle report for the same record, unless the program is working, asks
// what the terminal supports, or clears a record.
func quiet(pairs string) string {
	fields := strings.Split(pairs, ":")
	state := ""

	for _, field := range fields {
		key, value, _ := strings.Cut(field, "=")

		if strings.TrimSpace(key) == "state" {
			state = strings.TrimSpace(value)
		}
	}

	if state != "blocked" && state != "done" && state != "error" {
		return pairs
	}

	kept := []string{"state=idle"}

	for _, field := range fields {
		key, _, _ := strings.Cut(field, "=")
		key = strings.TrimSpace(key)

		if key == "app" || key == "id" || key == "title" {
			kept = append(kept, field)
		}
	}

	return strings.Join(kept, ":")
}
