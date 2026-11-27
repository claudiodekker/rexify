// Package bridge runs a program in a Rex terminal and shows and drives it from the calling terminal.
package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"

	"github.com/claudiodekker/rexify/internal/rex"
	"golang.org/x/term"
)

// Options are the caller's choices for how the bridge runs a program.
type Options struct {
	// Quiet keeps Rex from notifying about the program, for a terminal that already does.
	Quiet bool

	// Session names the Rex session that holds the program, beside the others started with that name.
	Session string
}

// Bridge connects the calling terminal to one Rex terminal block.
type Bridge struct {
	// client is the control connection to the Rex server.
	client *rex.Client

	// quiet keeps Rex from notifying about the program.
	quiet bool

	// session names the session that holds the block.
	session string

	// sessionID is the session that holds the block.
	sessionID string

	// blockID is the terminal block running the program.
	blockID string

	// owner is the client whose size the block uses, as Rex last reported it.
	owner atomic.Value

	// input carries what is typed in the calling terminal to the block, in order.
	input chan []byte
}

// Run starts command in the project's tab of the chosen Rex session and bridges it to this terminal until it exits.
//
// It returns the program's exit status. If this terminal hangs up first, the program is closed with it, because the
// program belongs to this terminal.
func Run(command []string, options Options) (int, error) {
	ctx := context.Background()

	client, err := rex.Dial(ctx, rex.SocketPath())
	if err != nil {
		return 1, fmt.Errorf("rexify: connecting to Rex: %w", err)
	}

	defer client.Close()

	handoffPath, err := newHandoffPath()
	if err != nil {
		return 1, err
	}

	defer os.RemoveAll(filepath.Dir(handoffPath))

	block, err := blockOptions(handoffPath, command)
	if err != nil {
		return 1, err
	}

	bridge := &Bridge{
		client:  client,
		quiet:   options.Quiet,
		session: options.Session,
		input:   make(chan []byte, 64),
	}

	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)

	if err := bridge.open(ctx, block); err != nil {
		return 1, err
	}

	status, err := bridge.attend(ctx, handoffPath, hangup)

	// A program the bridge can't show would run on in Rex with nobody to see it.
	if err != nil {
		bridge.close(ctx)
	}

	bridge.closeSessionIfEmpty(ctx)

	return status, err
}

// attend shows the block in this terminal and starts the program in it, until it exits or this terminal hangs up.
func (b *Bridge) attend(ctx context.Context, handoffPath string, hangup chan os.Signal) (int, error) {
	stream, err := b.client.OpenTerminalStream(ctx, b.sessionID, b.blockID)
	if err != nil {
		return 1, err
	}

	defer stream.Close()

	if err := b.takeOwnership(ctx); err != nil {
		return 1, err
	}

	if restore, err := makeRaw(); err == nil {
		defer restore()

		// Rex's terminal starts blank and reset. This one must match it, because the program moves the cursor
		// relative to where it starts, and both terminals draw the same bytes.
		os.Stdout.WriteString("\x1b[!p\x1b[H\x1b[2J")
	}

	if err := writeHandoff(handoffPath, handoff{Env: os.Environ(), Quiet: b.quiet}); err != nil {
		return 1, err
	}

	go b.followOwner()
	go b.readInput()
	go b.writeInput(ctx)

	return b.pump(ctx, stream, hangup)
}

// open creates the block in the project's tab of the session, opening the tab and the session when needed.
func (b *Bridge) open(ctx context.Context, block map[string]any) error {
	unlock, err := lockSession()
	if err != nil {
		return err
	}

	defer unlock()

	cwd, _ := os.Getwd()
	project := projectName(cwd)
	block["label"] = filepath.Base(cwd)

	sessionID, err := b.findSession(ctx)
	if err != nil {
		return err
	}

	if sessionID == "" {
		return b.createSession(ctx, project, block)
	}

	err = b.addToProject(ctx, sessionID, project, block)

	// The session's last program may have closed it since it was found.
	if rex.IsSessionNotFound(err) {
		return b.createSession(ctx, project, block)
	}

	return err
}

// addToProject creates the block beside the project's other programs, or in a new tab when the project has none.
func (b *Bridge) addToProject(ctx context.Context, sessionID, project string, block map[string]any) error {
	b.sessionID = sessionID

	if err := b.client.Call(ctx, "session.attach", map[string]any{"session_id": sessionID}, nil); err != nil {
		return err
	}

	var view sessionView

	if err := b.client.Call(ctx, "session.view", map[string]string{"session_id": sessionID}, &view); err != nil {
		return err
	}

	tab, found := view.tab(project)

	if found {
		err := b.split(ctx, tab, block)

		// The tab's last program may have closed it since the view.
		if !rex.IsNotFound(err) {
			return err
		}
	}

	return b.addTab(ctx, project, block)
}

// split adds the block to the tab as one more column, as wide as each of the others.
func (b *Bridge) split(ctx context.Context, tab projectTab, block map[string]any) error {
	var created struct {
		BlockIDs []string `json:"block_ids"`
	}

	err := b.client.Call(ctx, "session.new_split", map[string]any{
		"session_id": b.sessionID,
		"anchor_id":  tab.anchorID,
		"direction":  "horizontal",
		"side":       "after",
		"ratio":      float64(tab.programs) / float64(tab.programs+1),
		"layout":     map[string]any{"block": block},
		"focus":      false,
	}, &created)
	if err != nil {
		return err
	}

	b.blockID = created.BlockIDs[0]

	return nil
}

// addTab creates the block in a new tab of the session, labelled with the project.
func (b *Bridge) addTab(ctx context.Context, project string, block map[string]any) error {
	var window struct {
		BlockIDs []string `json:"block_ids"`
	}

	err := b.client.Call(ctx, "session.new_window", map[string]any{
		"session_id":   b.sessionID,
		"window_label": project,
		"layout":       map[string]any{"block": block},
		"focus":        false,
	}, &window)
	if err != nil {
		return err
	}

	b.blockID = window.BlockIDs[0]

	return nil
}

// createSession creates the session with the block in the project's tab, and attaches to it.
func (b *Bridge) createSession(ctx context.Context, project string, block map[string]any) error {
	var created struct {
		SessionID      string `json:"session_id"`
		InitialWindows []struct {
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}

	err := b.client.Call(ctx, "session.create", map[string]any{
		"label":           b.session,
		"initial_windows": []any{map[string]any{"window_label": project, "layout": map[string]any{"block": block}}},
	}, &created)
	if err != nil {
		return err
	}

	b.sessionID = created.SessionID
	b.blockID = created.InitialWindows[0].BlockIDs[0]

	return b.client.Call(ctx, "session.attach", map[string]any{"session_id": b.sessionID}, nil)
}

// takeOwnership makes this terminal's size the block's size.
func (b *Bridge) takeOwnership(ctx context.Context) error {
	err := b.client.Call(ctx, "session.own_block", map[string]any{
		"session_id": b.sessionID,
		"block_ids":  []string{b.blockID},
		"mode":       "take",
	}, nil)
	if err != nil {
		return err
	}

	b.owner.Store(b.client.ID)

	return b.resize(ctx)
}

// resize asks for this terminal's size. It applies at once while this client owns the block.
func (b *Bridge) resize(ctx context.Context) error {
	columns, rows := terminalSize()
	args := map[string]int{"columns": columns, "rows": rows}

	return b.client.CallBlock(ctx, b.sessionID, b.blockID, "com.superlogical.terminal.resize", args, nil)
}

// closeSessionIfEmpty closes the session once its last tab has closed, so Rex keeps no empty session around.
func (b *Bridge) closeSessionIfEmpty(ctx context.Context) {
	unlock, err := lockSession()
	if err != nil {
		return
	}

	defer unlock()

	var view struct {
		Windows []struct {
			WindowID string `json:"window_id"`
		} `json:"windows"`
	}

	err = b.client.Call(ctx, "session.view", map[string]string{"session_id": b.sessionID}, &view)
	if err != nil || len(view.Windows) > 0 {
		return
	}

	b.client.Call(ctx, "session.destroy", map[string]string{"session_id": b.sessionID}, nil)
}

// close closes the block, which hangs up the program running in it.
func (b *Bridge) close(ctx context.Context) error {
	return b.client.Call(ctx, "block.close", map[string]string{"session_id": b.sessionID, "block_id": b.blockID}, nil)
}

// isOwner determines if this client's size is the one the block uses.
func (b *Bridge) isOwner() bool {
	owner, _ := b.owner.Load().(string)

	return owner == b.client.ID
}

// pump copies the block's output to this terminal until the block closes or this terminal hangs up.
func (b *Bridge) pump(ctx context.Context, stream *rex.Stream, hangup chan os.Signal) (int, error) {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)

	chunks := make(chan []byte)
	failure := make(chan error, 1)

	go readStream(ctx, stream, chunks, failure)

	output := NewOutput(stream.Nonce)

	var exited *Message

	for {
		select {
		case sig := <-hangup:
			b.close(ctx)

			return 128 + int(sig.(syscall.Signal)), nil
		case <-resized:
			go b.resize(ctx)
		case <-b.client.Done():
			return 1, errors.New("rexify: lost the connection to Rex")
		case err := <-failure:
			return closedStatus(err, exited)
		case chunk := <-chunks:
			exited = show(output, chunk, exited)
		}
	}
}

// show writes the program output in a chunk of the stream, and returns the program's exit once the chunk reports it.
func show(output *Output, chunk []byte, exited *Message) *Message {
	text, messages := output.Write(chunk)
	os.Stdout.Write(text)

	for _, message := range messages {
		if message.Type == "child_exited" {
			exited = &message
		}
	}

	return exited
}

// readStream sends each chunk of the stream to chunks, and why it ended to failure.
func readStream(ctx context.Context, stream *rex.Stream, chunks chan<- []byte, failure chan<- error) {
	for {
		chunk, err := stream.Read(ctx)
		if err != nil {
			failure <- err

			return
		}

		chunks <- chunk
	}
}

// closedStatus turns the end of the stream into the bridge's exit status.
func closedStatus(err error, exited *Message) (int, error) {
	if !rex.IsBlockClosed(err) {
		return 1, fmt.Errorf("rexify: output stream ended: %w", err)
	}

	if exited == nil {
		// The tab was closed in Rex before the program exited, which hangs it up.
		return 128 + int(syscall.SIGHUP), nil
	}

	if exited.ExitCode < 0 {
		// Rex reports a program ended by a signal without its status.
		return 1, nil
	}

	return exited.ExitCode, nil
}

// readInput reads what is typed in this terminal and queues it for the block, whole characters and replies at a time.
func (b *Bridge) readInput() {
	buffer := make([]byte, 32*1024)

	var cut []byte

	for {
		n, err := os.Stdin.Read(buffer)

		if n > 0 {
			var whole, held []byte

			whole, cut = SplitUTF8(append(cut, buffer[:n]...))
			whole, held = DropReports(whole)
			cut = append(append([]byte(nil), held...), cut...)

			if len(whole) > 0 {
				b.input <- whole
			}
		}

		if err != nil {
			return
		}
	}
}

// writeInput types queued input into the block, one call at a time so it arrives in order.
//
// Typing here claims the block back, so the program takes this terminal's size again after someone used it from
// another Rex client.
func (b *Bridge) writeInput(ctx context.Context) {
	for data := range b.input {
		data = drainInto(data, b.input)

		if !b.isOwner() {
			b.takeOwnership(ctx)
		}

		args := map[string]string{"data": string(data)}
		b.client.CallBlock(ctx, b.sessionID, b.blockID, "com.superlogical.terminal.write", args, nil)
	}
}

// followOwner tracks who owns the block from the session's events.
func (b *Bridge) followOwner() {
	for event := range b.client.Events() {
		var session struct {
			Event struct {
				Type    string `json:"type"`
				Payload struct {
					BlockID string `json:"block_id"`
					Owner   string `json:"owner"`
				} `json:"payload"`
			} `json:"event"`
		}

		if event.Type != "session_event" || json.Unmarshal(event.Payload, &session) != nil {
			continue
		}

		if session.Event.Type == "block_owner_changed" && session.Event.Payload.BlockID == b.blockID {
			b.owner.Store(session.Event.Payload.Owner)
		}
	}
}

// findSession returns the ID of the session with the bridge's name, or an empty string if there is none.
func (b *Bridge) findSession(ctx context.Context) (string, error) {
	var list struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}

	if err := b.client.Call(ctx, "session.list", nil, &list); err != nil {
		return "", err
	}

	for _, session := range list.Sessions {
		if session.Label == b.session {
			return session.SessionID, nil
		}
	}

	return "", nil
}

// blockOptions returns the terminal options that run command through the launcher, at this terminal's size.
func blockOptions(handoffPath string, command []string) (map[string]any, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	columns, rows := terminalSize()
	launch := append([]string{self, LaunchCommand, handoffPath}, command...)

	return map[string]any{
		"flavor": "com.superlogical.terminal.shell",
		"options": map[string]any{
			"shell":   "none",
			"login":   false,
			"command": launch,
			"cwd":     cwd,
			"size":    map[string]int{"columns": columns, "rows": rows},
			"exit":    map[string]any{"on_completion": true, "quick_exit_threshold_ms": 0},
		},
	}, nil
}

// drainInto appends whatever else is already queued, so a burst of input goes out in one call.
func drainInto(data []byte, queue chan []byte) []byte {
	for {
		select {
		case more := <-queue:
			data = append(data, more...)
		default:
			return data
		}
	}
}

// terminalSize returns this terminal's size, or 80 by 24 when it has none.
func terminalSize() (int, int) {
	columns, rows, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || columns <= 0 || rows <= 0 {
		return 80, 24
	}

	return columns, rows
}

// makeRaw puts this terminal in raw mode, so every key reaches the program, and returns how to undo it.
func makeRaw() (func(), error) {
	fd := int(os.Stdin.Fd())

	if !term.IsTerminal(fd) {
		return nil, errors.New("rexify: standard input is not a terminal")
	}

	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}

	return func() { term.Restore(fd, state) }, nil
}
