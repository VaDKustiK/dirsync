package devices

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	dialTimeout  = 6 * time.Second
	pairTimeout  = 90 * time.Second
	peerTimeout  = 12 * time.Second
	pingInterval = 3 * time.Second
	frameLimit   = 2048
)

type message struct {
	Type    string `json:"type"`
	Name    string `json:"name,omitempty"`
	OS      string `json:"os,omitempty"`
	Version string `json:"version,omitempty"`
	Port    int    `json:"port,omitempty"`
	Known   bool   `json:"known,omitempty"`
}

func readMessage(reader *bufio.Reader) (message, error) {
	var m message
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(line, &m); err != nil {
		return m, errors.New("invalid DirSync message")
	}
	return m, nil
}

func validLabel(text string, maxBytes int) bool {
	return text != "" && len(text) <= maxBytes && utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl)
}

func exchangeHello(conn *tls.Conn, reader *bufio.Reader, local message, outgoing bool) (Peer, bool, error) {
	if outgoing {
		if err := json.NewEncoder(conn).Encode(local); err != nil {
			return Peer{}, false, err
		}
	}
	remote, err := readMessage(reader)
	if err != nil {
		return Peer{}, false, err
	}
	if remote.Type != "hello" || !validLabel(remote.Name, 100) || !validLabel(remote.OS, 20) ||
		!validLabel(remote.Version, 30) || remote.Port < 1 || remote.Port > 65535 {
		return Peer{}, false, errors.New("invalid DirSync device information")
	}
	if !outgoing {
		if err := json.NewEncoder(conn).Encode(local); err != nil {
			return Peer{}, false, err
		}
	}
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return Peer{}, false, err
	}
	cert := conn.ConnectionState().PeerCertificates[0]
	return Peer{ID: fingerprint(cert), Name: remote.Name, OS: remote.OS, Version: remote.Version,
		Address: net.JoinHostPort(host, strconv.Itoa(remote.Port))}, remote.Known, nil
}

func exchangeApproval(ctx context.Context, conn net.Conn, reader *bufio.Reader, decisions <-chan bool, trusted bool) error {
	remote := make(chan error, 1)
	go func() {
		m, err := readMessage(reader)
		if err == nil && m.Type != "approve" {
			err = errors.New("the other device did not approve pairing")
		}
		remote <- err
	}()

	send := func(approved bool) error {
		if !approved {
			_ = json.NewEncoder(conn).Encode(message{Type: "reject"})
			return errors.New("pairing rejected")
		}
		return json.NewEncoder(conn).Encode(message{Type: "approve"})
	}
	if trusted {
		if err := send(true); err != nil {
			return err
		}
	} else {
		select {
		case approved := <-decisions:
			if err := send(approved); err != nil {
				return err
			}
		case err := <-remote:
			if err != nil {
				return err
			}
			select {
			case approved := <-decisions:
				return send(approved)
			case <-ctx.Done():
				return ctx.Err()
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	select {
	case err := <-remote:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func heartbeat(ctx context.Context, conn net.Conn, reader *bufio.Reader, outgoing bool) error {
	for {
		if outgoing {
			timer := time.NewTimer(pingInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if err := conn.SetDeadline(time.Now().Add(peerTimeout)); err != nil {
			return err
		}
		if outgoing {
			if err := json.NewEncoder(conn).Encode(message{Type: "ping"}); err != nil {
				return err
			}
		}
		msg, err := readMessage(reader)
		if err != nil {
			return err
		}
		if outgoing && msg.Type != "pong" || !outgoing && msg.Type != "ping" {
			return errors.New("unexpected message from the connected device")
		}
		if !outgoing {
			if err := json.NewEncoder(conn).Encode(message{Type: "pong"}); err != nil {
				return err
			}
		}
	}
}
