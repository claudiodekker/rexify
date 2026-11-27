// Package rex speaks the Rex server's control and data protocols, as the server documents them at /llms.txt.
package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// apiRevision is the control API revision this client was written against.
const apiRevision = 24

// Version is the rexify version this client reports to the server. A release build sets it with -ldflags.
var Version = "dev"

// Client is one control connection to a Rex server.
type Client struct {
	// socket is the path of the server's Unix socket.
	socket string

	// conn is the control WebSocket.
	conn *websocket.Conn

	// nextID numbers the requests sent on the connection.
	nextID atomic.Uint64

	// mu guards pending.
	mu sync.Mutex

	// pending holds the requests still waiting for their response, by id.
	pending map[string]chan response

	// events receives the server's events, in order.
	events chan Event

	// done is closed once the connection stops reading.
	done chan struct{}

	// err is why the connection stopped reading.
	err error

	// ID is the server's ID for this client, such as client:<uuid>.
	ID string
}

// Event is one event from the server, with its name and fields.
type Event struct {
	// Type is the event's name, such as session_event.
	Type string `json:"type"`

	// Payload holds the event's fields.
	Payload json.RawMessage `json:"payload"`
}

// Error is a failed method call.
type Error struct {
	// Code is the kind of failure, such as not_found.
	Code string `json:"code"`

	// Message describes the failure for people.
	Message string `json:"message"`

	// Status is the HTTP-like status of the failure.
	Status int `json:"status"`
}

// response is the server's answer to one request.
type response struct {
	// Payload is the method's result.
	Payload json.RawMessage

	// Error is why the request failed.
	Error *Error
}

// IsSessionNotFound determines if err means the session a call named doesn't exist, such as after it closed.
func IsSessionNotFound(err error) bool {
	var failure *Error

	return errors.As(err, &failure) && failure.Code == "session_not_found"
}

// IsNotFound determines if err means something a call named doesn't exist, such as a window that closed.
func IsNotFound(err error) bool {
	var failure *Error

	return errors.As(err, &failure) && failure.Code == "not_found"
}

// Error describes the failed call.
func (e *Error) Error() string {
	return fmt.Sprintf("rex: [%s] %s", e.Code, e.Message)
}

// SocketPath returns the local Rex server's socket, preferring the REX_SERVER of a terminal Rex started.
func SocketPath() string {
	if server, err := url.Parse(os.Getenv("REX_SERVER")); err == nil && server.Scheme == "unix" {
		return server.Path
	}

	home, _ := os.UserHomeDir()

	return filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
}

// Dial opens a control connection to the server listening on socket.
func Dial(ctx context.Context, socket string) (*Client, error) {
	conn, err := dialWebSocket(ctx, socket, "/api/control", "rex.control.v1")
	if err != nil {
		return nil, err
	}

	conn.SetReadLimit(16 << 20)

	id, err := greet(ctx, conn)
	if err != nil {
		conn.CloseNow()

		return nil, err
	}

	client := &Client{
		socket:  socket,
		conn:    conn,
		pending: map[string]chan response{},
		events:  make(chan Event, 1024),
		done:    make(chan struct{}),
		ID:      id,
	}

	go client.read()

	return client, nil
}

// Events returns the channel of server events. It closes when the connection does.
func (c *Client) Events() <-chan Event {
	return c.events
}

// Done returns a channel that closes once the connection has stopped.
func (c *Client) Done() <-chan struct{} {
	return c.done
}

// Close closes the connection with a close frame, which ends the client on the server at once.
func (c *Client) Close() error {
	return c.conn.Close(websocket.StatusNormalClosure, "")
}

// Call runs a method and decodes its result into result, which may be nil.
func (c *Client) Call(ctx context.Context, method string, payload any, result any) error {
	id := strconv.FormatUint(c.nextID.Add(1), 10)
	answer := make(chan response, 1)

	c.mu.Lock()
	c.pending[id] = answer
	c.mu.Unlock()

	defer c.forget(id)

	request, err := json.Marshal(map[string]any{"type": "request", "id": id, "method": method, "payload": payload})
	if err != nil {
		return err
	}

	if err := c.conn.Write(ctx, websocket.MessageText, request); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return fmt.Errorf("rex: connection closed during [%s]: %w", method, c.err)
	case reply := <-answer:
		return reply.decode(result)
	}
}

// CallBlock runs a method a block provides, such as com.superlogical.terminal.write.
func (c *Client) CallBlock(ctx context.Context, sessionID, blockID, method string, args any, result any) error {
	payload := map[string]any{"session_id": sessionID, "block_id": blockID, "args": args}

	return c.Call(ctx, method, payload, result)
}

// forget stops waiting for the response to request id.
func (c *Client) forget(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// read dispatches every message from the server until the connection ends.
func (c *Client) read() {
	defer close(c.done)
	defer close(c.events)

	for {
		var message struct {
			Type    string          `json:"type"`
			ID      string          `json:"id"`
			Payload json.RawMessage `json:"payload"`
			Error   *Error          `json:"error"`
		}

		if err := readJSON(context.Background(), c.conn, &message); err != nil {
			c.err = err

			return
		}

		switch message.Type {
		case "event":
			c.dispatchEvent(message.Payload)
		case "response":
			c.dispatchResponse(message.ID, response{Payload: message.Payload, Error: message.Error})
		}
	}
}

// dispatchEvent hands one event to the events channel, dropping it when nobody keeps up.
func (c *Client) dispatchEvent(payload json.RawMessage) {
	var event Event
	if json.Unmarshal(payload, &event) != nil {
		return
	}

	select {
	case c.events <- event:
	default:
	}
}

// dispatchResponse hands a response to the request waiting for it.
func (c *Client) dispatchResponse(id string, reply response) {
	c.mu.Lock()
	answer := c.pending[id]
	c.mu.Unlock()

	if answer != nil {
		answer <- reply
	}
}

// decode returns the call's error, or decodes its result into result when result isn't nil.
func (r response) decode(result any) error {
	if r.Error != nil {
		return r.Error
	}

	if result == nil {
		return nil
	}

	return json.Unmarshal(r.Payload, result)
}

// greet sends the hello, checks the welcome that answers it and returns the client's ID.
func greet(ctx context.Context, conn *websocket.Conn) (string, error) {
	hello, _ := json.Marshal(map[string]any{
		"type":         "hello",
		"api_revision": apiRevision,
		"client":       map[string]string{"kind": "cli", "name": "rexify", "version": Version},
	})

	if err := conn.Write(ctx, websocket.MessageText, hello); err != nil {
		return "", err
	}

	var welcome struct {
		Type     string `json:"type"`
		Protocol string `json:"protocol"`
		Client   struct {
			ID string `json:"id"`
		} `json:"client"`
	}

	if err := readJSON(ctx, conn, &welcome); err != nil {
		return "", err
	}

	if welcome.Type != "welcome" || welcome.Protocol != "rex.control.v1" {
		return "", fmt.Errorf("rex: unexpected first message [%s]", welcome.Type)
	}

	return welcome.Client.ID, nil
}

// readJSON reads one text message and decodes it into v.
func readJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	kind, data, err := conn.Read(ctx)
	if err != nil {
		return err
	}

	if kind != websocket.MessageText {
		return errors.New("rex: unexpected binary message on the control connection")
	}

	return json.Unmarshal(data, v)
}

// dialWebSocket opens a WebSocket to path on the server's Unix socket.
func dialWebSocket(ctx context.Context, socket, path, subprotocol string) (*websocket.Conn, error) {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer

			return dialer.DialContext(ctx, "unix", socket)
		},
	}

	conn, _, err := websocket.Dial(ctx, "ws://localhost"+path, &websocket.DialOptions{
		HTTPClient:      &http.Client{Transport: transport},
		Subprotocols:    []string{subprotocol},
		CompressionMode: websocket.CompressionDisabled,
	})

	return conn, err
}
