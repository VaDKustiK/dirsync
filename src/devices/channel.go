package devices

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const (
	MaxResponseSize = 16 << 20
	maxRequestSize  = MaxResponseSize
	maxErrorSize    = 1024
	requestTimeout  = 5 * time.Minute
)

type RequestHandler func(context.Context, Peer, uint64, []byte) ([]byte, error)
type RequestFunc func(context.Context, string, []byte) ([]byte, error)

// AttachRequests is called once during setup, before the device service starts.
// Only the desktop pair service receives the request function.
func AttachRequests(s *Service, handler RequestHandler, onForget func(string) error) RequestFunc {
	s.handler = handler
	s.onForget = onForget
	return func(ctx context.Context, peerID string, body []byte) ([]byte, error) {
		s.mu.Lock()
		current := s.active
		if current == nil || current.phase != "connected" || current.peer.ID != peerID {
			s.mu.Unlock()
			return nil, errors.New("connect to the device for this pair")
		}
		channel := current.channel
		s.mu.Unlock()
		return channel.request(ctx, body)
	}
}

func ConnectionContext(s *Service, id uint64) (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.active
	if current == nil || current.id != id || current.phase != "connected" || current.ctx.Err() != nil {
		return nil, false
	}
	return current.ctx, true
}

type reply struct {
	body []byte
	err  error
}

type peerChannel struct {
	ctx       context.Context
	conn      net.Conn
	supported bool
	writeMu   sync.Mutex
	mu        sync.Mutex
	next      uint64
	waiting   chan reply
	incoming  uint64
	cancel    context.CancelFunc
}

func newPeerChannel(ctx context.Context, conn net.Conn, supported bool) *peerChannel {
	return &peerChannel{ctx: ctx, conn: conn, supported: supported}
}

func (c *peerChannel) write(header message, body []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.conn.SetWriteDeadline(time.Now().Add(peerTimeout)); err != nil {
		return err
	}
	header.Size = len(body)
	if err := json.NewEncoder(c.conn).Encode(header); err != nil {
		c.conn.Close()
		return err
	}
	if len(body) > 0 {
		if _, err := c.conn.Write(body); err != nil {
			c.conn.Close()
			return err
		}
	}
	return nil
}

func (c *peerChannel) request(parent context.Context, body []byte) ([]byte, error) {
	if !c.supported {
		return nil, errors.New("the connected device needs a DirSync version with directory pairs")
	}
	if len(body) == 0 || len(body) > maxRequestSize {
		return nil, errors.New("invalid directory pair request")
	}
	ctx, cancel := context.WithTimeout(parent, requestTimeout)
	defer cancel()
	c.mu.Lock()
	if c.waiting != nil {
		c.mu.Unlock()
		return nil, errors.New("another directory pair request is active")
	}
	c.next++
	id := c.next
	waiting := make(chan reply, 1)
	c.waiting = waiting
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.waiting = nil
		c.mu.Unlock()
	}()
	if err := c.write(message{Type: "request", ID: id}, body); err != nil {
		return nil, err
	}
	select {
	case result := <-waiting:
		return result.body, result.err
	case <-ctx.Done():
		_ = c.write(message{Type: "cancel", ID: id}, nil)
		return nil, ctx.Err()
	case <-c.ctx.Done():
		return nil, errors.New("the device disconnected")
	}
}

func (c *peerChannel) run(reader *bufio.Reader, outgoing bool, handle func(context.Context, []byte) ([]byte, error)) error {
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	if outgoing {
		go func() {
			ticker := time.NewTicker(pingInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if c.write(message{Type: "ping"}, nil) != nil {
						c.conn.Close()
						return
					}
				}
			}
		}()
	}
	for {
		if err := c.conn.SetReadDeadline(time.Now().Add(peerTimeout)); err != nil {
			return err
		}
		header, err := readMessage(reader)
		if err != nil {
			return err
		}
		switch {
		case header.Type == "ping" && !outgoing && header.Size == 0:
			if err := c.write(message{Type: "pong"}, nil); err != nil {
				return err
			}
		case header.Type == "pong" && outgoing && header.Size == 0:
		case c.supported && header.ID != 0:
			if err := c.dispatch(ctx, header, reader, handle); err != nil {
				return err
			}
		default:
			return errors.New("unexpected message from the connected device")
		}
	}
}

func (c *peerChannel) dispatch(ctx context.Context, header message, reader *bufio.Reader, handle func(context.Context, []byte) ([]byte, error)) error {
	switch header.Type {
	case "request":
		if header.Size <= 0 || header.Size > maxRequestSize || header.Failed {
			break
		}
		body := make([]byte, header.Size)
		if _, err := io.ReadFull(reader, body); err != nil {
			return err
		}
		c.mu.Lock()
		if c.cancel != nil {
			c.mu.Unlock()
			return c.sendReply(header.ID, nil, errors.New("the other device is busy"))
		}
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		c.incoming, c.cancel = header.ID, cancel
		c.mu.Unlock()
		go func() {
			defer cancel()
			body, err := handle(requestCtx, body)
			c.mu.Lock()
			c.incoming, c.cancel = 0, nil
			c.mu.Unlock()
			if requestCtx.Err() == nil && c.sendReply(header.ID, body, err) != nil {
				c.conn.Close()
			}
		}()
		return nil
	case "response":
		if header.Size < 0 || header.Size > MaxResponseSize || header.Failed && header.Size > maxErrorSize {
			break
		}
		body := make([]byte, header.Size)
		if _, err := io.ReadFull(reader, body); err != nil {
			return err
		}
		result := reply{body: body}
		if header.Failed {
			result = reply{err: errors.New(string(body))}
		}
		c.mu.Lock()
		if c.waiting != nil && c.next == header.ID {
			select {
			case c.waiting <- result:
			default:
			}
		}
		c.mu.Unlock()
		return nil
	case "cancel":
		if header.Size != 0 {
			break
		}
		c.mu.Lock()
		if c.cancel != nil && c.incoming == header.ID {
			c.cancel()
		}
		c.mu.Unlock()
		return nil
	}
	return errors.New("invalid directory pair message")
}

func (c *peerChannel) sendReply(id uint64, body []byte, err error) error {
	if len(body) > MaxResponseSize {
		err = errors.New("the folder metadata exceeds the comparison limit")
	}
	if err != nil {
		body = []byte(err.Error())
		body = body[:min(len(body), maxErrorSize)]
	}
	return c.write(message{Type: "response", ID: id, Failed: err != nil}, body)
}
