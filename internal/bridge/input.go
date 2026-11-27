package bridge

import (
	"bytes"
	"unicode/utf8"
)

// DropReports removes the replies a terminal sends to a program's queries, such as device attributes, cursor
// position, mode and color reports, and leaves typed input alone.
//
// Rex's own terminal already answers every query the program makes. The calling terminal sees the same queries in
// the output and answers them too, and those second answers would reach the program as typed text.
//
// It also returns the start of a reply cut off at the end of input, to put in front of the next read.
func DropReports(input []byte) ([]byte, []byte) {
	var kept []byte

	for len(input) > 0 {
		escape := bytes.IndexByte(input, 0x1b)

		if escape < 0 {
			return append(kept, input...), nil
		}

		kept = append(kept, input[:escape]...)
		input = input[escape:]

		length := reportLength(input)

		if length == 0 && isCutOffReply(input) {
			return kept, input
		}

		if length == 0 {
			kept = append(kept, input[0])
			length = 1
		}

		input = input[length:]
	}

	return kept, nil
}

// replyLimit is the longest terminal reply held back while the rest of it arrives, in bytes.
const replyLimit = 4096

// isCutOffReply determines if input is an OSC or DCS reply whose end hasn't arrived yet.
//
// A lone ESC ] or ESC P is an Alt key, so only one with more after it is taken for a reply.
func isCutOffReply(input []byte) bool {
	if len(input) <= 2 || len(input) > replyLimit {
		return false
	}

	return input[1] == ']' || input[1] == 'P'
}

// reportLength returns the length of the terminal report that input starts with, or 0 if it starts with none.
func reportLength(input []byte) int {
	if len(input) < 2 {
		return 0
	}

	switch input[1] {
	case ']', 'P':
		return stringLength(input)
	case '[':
		return csiReportLength(input)
	}

	return 0
}

// stringLength returns the length of the OSC or DCS sequence input starts with. A keyboard never sends either.
func stringLength(input []byte) int {
	for i := 2; i < len(input); i++ {
		if input[i] == 0x07 {
			return i + 1
		}

		if input[i] == 0x1b && i+1 < len(input) && input[i+1] == '\\' {
			return i + 2
		}
	}

	return 0
}

// csiReportLength returns the length of the CSI sequence input starts with, if it is a report and not a key.
func csiReportLength(input []byte) int {
	end := 2

	for end < len(input) && input[end] >= 0x20 && input[end] <= 0x3f {
		end++
	}

	for end < len(input) && input[end] >= 0x20 && input[end] <= 0x2f {
		end++
	}

	if end >= len(input) || input[end] < 0x40 || input[end] > 0x7e {
		return 0
	}

	if !isReport(input[2:end], input[end]) {
		return 0
	}

	return end + 1
}

// isReport determines if a CSI sequence with these parameters and final byte is a terminal's reply to a query.
func isReport(params []byte, final byte) bool {
	marker := byte(0)

	if len(params) > 0 && bytes.IndexByte([]byte("<=>?"), params[0]) >= 0 {
		marker = params[0]
	}

	switch final {
	case 'R':
		// Cursor position reports. A modified F3 key reads as row 1, so that row passes.
		return bytes.Contains(params, []byte(";")) && !bytes.HasPrefix(params, []byte("1;"))
	case 'c':
		// Device attributes.
		return marker == '?' || marker == '>' || marker == '='
	case 'n':
		// Status reports, such as the color scheme.
		return marker == '?'
	case 't':
		// Window size reports.
		return marker == 0 && len(params) > 0
	case 'u':
		// Kitty keyboard flags. Kitty key events carry no marker.
		return marker == '?'
	case 'y':
		// Mode reports end in "$y".
		return bytes.HasSuffix(params, []byte("$"))
	}

	return false
}

// SplitUTF8 splits input into its longest prefix of whole characters and the bytes of a character cut off at its end.
func SplitUTF8(input []byte) ([]byte, []byte) {
	for back := 1; back <= utf8.UTFMax && back <= len(input); back++ {
		start := len(input) - back

		if !utf8.RuneStart(input[start]) {
			continue
		}

		if utf8.FullRune(input[start:]) {
			return input, nil
		}

		return input[:start], input[start:]
	}

	return input, nil
}
