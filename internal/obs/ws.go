package obs

// A small WebSocket (RFC 6455) connection: just what talking to OBS needs. Text messages only, no
// compression, no fragmented sends. The standard library has no WebSocket client, and SetupMan uses
// no other packages (pure Go, standard library only).

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Frame opcodes.
const (
	opCont  = 0x0
	opText  = 0x1
	opBin   = 0x2
	opClose = 0x8
	opPing  = 0x9
	opPong  = 0xA
)

// maxMessage limits one message from OBS (its largest answers, e.g. GetVersion, are a few kB).
const maxMessage = 16 << 20

// wsConn is one WebSocket connection. mask = true on the client side (RFC 6455: a client masks
// every frame it sends, a server never does).
type wsConn struct {
	c    net.Conn
	br   *bufio.Reader
	mask bool
	wmu  sync.Mutex
}

// wsAccept is the Sec-WebSocket-Accept answer to a key.
func wsAccept(key string) string {
	h := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

// dialWS opens a WebSocket connection to ws://addr/ with the given subprotocol.
func dialWS(addr, protocol string, timeout time.Duration) (*wsConn, error) {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(timeout))
	var k [16]byte
	if _, err := rand.Read(k[:]); err != nil {
		c.Close()
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(k[:])
	req := "GET / HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: " + protocol + "\r\n\r\n"
	if _, err := io.WriteString(c, req); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		c.Close()
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		c.Close()
		return nil, fmt.Errorf("not a WebSocket server (HTTP %d)", resp.StatusCode)
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != wsAccept(key) {
		c.Close()
		return nil, errors.New("wrong WebSocket handshake answer")
	}
	_ = c.SetDeadline(time.Time{})
	return &wsConn{c: c, br: br, mask: true}, nil
}

// writeFrame sends one complete frame.
func (w *wsConn) writeFrame(op byte, payload []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	mbit := byte(0)
	if w.mask {
		mbit = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		hdr = append(hdr, mbit|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, mbit|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, mbit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	data := payload
	if w.mask {
		var m [4]byte
		if _, err := rand.Read(m[:]); err != nil {
			return err
		}
		hdr = append(hdr, m[:]...)
		data = make([]byte, len(payload))
		for i, b := range payload {
			data[i] = b ^ m[i&3]
		}
	}
	_ = w.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := w.c.Write(append(hdr, data...)); err != nil {
		return err
	}
	return nil
}

// WriteText sends one text message.
func (w *wsConn) WriteText(b []byte) error { return w.writeFrame(opText, b) }

// ReadMessage returns the next text or binary message. Pings are answered on the way; a close
// frame ends the connection with io.EOF.
func (w *wsConn) ReadMessage() ([]byte, error) {
	var msg []byte
	started := false
	for {
		var h [2]byte
		if _, err := io.ReadFull(w.br, h[:]); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0F
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7F)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > maxMessage || uint64(len(msg))+n > maxMessage {
			return nil, errors.New("message too large")
		}
		var m [4]byte
		if masked {
			if _, err := io.ReadFull(w.br, m[:]); err != nil {
				return nil, err
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(w.br, p); err != nil {
			return nil, err
		}
		if masked {
			for i := range p {
				p[i] ^= m[i&3]
			}
		}
		switch op {
		case opPing:
			if err := w.writeFrame(opPong, p); err != nil {
				return nil, err
			}
			continue
		case opPong:
			continue
		case opClose:
			_ = w.writeFrame(opClose, nil)
			if len(p) >= 2 {
				return nil, &CloseError{Code: int(binary.BigEndian.Uint16(p)), Reason: strings.TrimSpace(string(p[2:]))}
			}
			return nil, io.EOF
		case opText, opBin:
			if started {
				return nil, errors.New("WebSocket: new message inside a fragmented one")
			}
			started, msg = true, p
		case opCont:
			if !started {
				return nil, errors.New("WebSocket: continuation without a message")
			}
			msg = append(msg, p...)
		default:
			return nil, fmt.Errorf("WebSocket: unknown frame type %d", op)
		}
		if fin {
			return msg, nil
		}
	}
}

// Close ends the connection.
func (w *wsConn) Close() error {
	_ = w.writeFrame(opClose, []byte{0x03, 0xE8}) // 1000: normal closure
	return w.c.Close()
}

// CloseError is a close frame from the other side, e.g. OBS refusing the password (4009).
type CloseError struct {
	Code   int
	Reason string
}

func (e *CloseError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("connection closed by OBS (%d: %s)", e.Code, e.Reason)
	}
	return fmt.Sprintf("connection closed by OBS (%d)", e.Code)
}
