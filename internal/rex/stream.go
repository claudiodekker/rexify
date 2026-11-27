package rex

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"

	"github.com/coder/websocket"
)

// terminalSubprotocol is the data subprotocol that carries a terminal's output.
const terminalSubprotocol = "rex.data.terminal.v1"

// Stream is a data connection carrying one terminal's output.
type Stream struct {
	// conn is the data WebSocket.
	conn *websocket.Conn

	// Nonce marks the stream's own control sequences, so they can be told apart from look-alikes a program printed.
	Nonce uint64
}

// OpenTerminalStream opens the output stream of a terminal block. The client must be attached to the session.
func (c *Client) OpenTerminalStream(ctx context.Context, sessionID, blockID string) (*Stream, error) {
	var ticket struct {
		Ticket string `json:"ticket"`
	}

	err := c.Call(ctx, "data.connect", map[string]string{
		"session_id":  sessionID,
		"block_id":    blockID,
		"data_ref_id": "terminal",
		"subprotocol": terminalSubprotocol,
	}, &ticket)
	if err != nil {
		return nil, err
	}

	secret, err := base64.RawURLEncoding.DecodeString(ticket.Ticket)
	if err != nil {
		return nil, fmt.Errorf("rex: malformed ticket: %w", err)
	}

	conn, err := dialWebSocket(ctx, c.socket, "/api/data", terminalSubprotocol)
	if err != nil {
		return nil, err
	}

	conn.SetReadLimit(1 << 20)

	nonce, err := handshake(ctx, conn, secret)
	if err != nil {
		conn.CloseNow()

		return nil, err
	}

	return &Stream{conn: conn, Nonce: nonce}, nil
}

// Read returns the next chunk of the stream. Chunk boundaries carry no meaning.
func (s *Stream) Read(ctx context.Context) ([]byte, error) {
	_, data, err := s.conn.Read(ctx)

	return data, err
}

// Close ends the stream.
func (s *Stream) Close() error {
	return s.conn.Close(websocket.StatusNormalClosure, "")
}

// IsBlockClosed determines if err means the stream ended because its block closed.
func IsBlockClosed(err error) bool {
	status := websocket.CloseStatus(err)

	return status == 4000 || status == websocket.StatusNormalClosure
}

// handshake sends the HELLO for a ticket and returns the channel nonce from the WELCOME.
func handshake(ctx context.Context, conn *websocket.Conn, secret []byte) (uint64, error) {
	hello := append([]byte{0x01}, secret...)

	if err := conn.Write(ctx, websocket.MessageBinary, hello); err != nil {
		return 0, err
	}

	_, reply, err := conn.Read(ctx)
	if err != nil {
		return 0, err
	}

	if len(reply) == 2 && reply[0] == 0x82 {
		return 0, fmt.Errorf("rex: data connection rejected with reason [0x%02x]", reply[1])
	}

	if len(reply) != 32 || reply[0] != 0x81 {
		return 0, fmt.Errorf("rex: malformed data handshake reply of [%d] bytes", len(reply))
	}

	return binary.LittleEndian.Uint64(reply[24:32]), nil
}
