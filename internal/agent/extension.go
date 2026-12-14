package agent

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"schemo/internal/platform"
)

// maxFrame bounds one socket frame, so a broken peer cannot make the app allocate without limit.
const maxFrame = 32 << 20

type client struct {
	conn net.Conn
	mu   sync.Mutex
	// heard: the extension popup probes the socket by connecting and leaving without a frame, and
	// such a probe is not a connected browser.
	heard bool
}

func (c *client) write(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return writeFrame(c.conn, payload)
}

// Extension is the socket the browser extension talks to through the native messaging relay.
type Extension struct {
	capture Capture
	dir     platform.DataDir
	build   platform.BuildInfo

	mu       sync.Mutex
	clients  map[*client]struct{}
	listener net.Listener
	closed   bool
	state    CaptureState
}

// ExtensionStatus is whether a browser is connected and its last report; an ended connection reports nothing.
type ExtensionStatus struct {
	Connected bool         `json:"connected"`
	State     CaptureState `json:"state"`
}

func NewExtension(capture Capture, dir platform.DataDir, build platform.BuildInfo) *Extension {
	return &Extension{capture: capture, dir: dir, build: build, clients: make(map[*client]struct{})}
}

// Start refuses a socket another running copy still answers on, and clears one left by a crash.
//
//wails:ignore
func (s *Extension) Start() error {
	path := s.dir.BridgeSocketPath()

	if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
		_ = conn.Close()
		return fmt.Errorf("another copy of the app is listening on %s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clearing %s: %w", path, err)
	}
	if err := s.dir.Create(); err != nil {
		return err
	}

	listener, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		log.Printf("[extension] %s could not be made private: %v", path, err)
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = listener.Close()
		_ = os.Remove(path)
		return errors.New("the app stopped before the bridge was up")
	}
	s.listener = listener
	s.mu.Unlock()
	log.Printf("[extension] listening on %s", path)

	go s.accept(listener)
	return nil
}

func (s *Extension) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("[extension] error: %v", err)
			}
			return
		}
		go s.serve(conn)
	}
}

// Shutdown closes the connections and removes the socket file, so the next start finds no stale one.
//
//wails:ignore
func (s *Extension) Shutdown(context.Context) error {
	s.mu.Lock()
	s.closed = true
	listener := s.listener
	s.listener = nil
	for c := range s.clients {
		_ = c.conn.Close()
	}
	s.clients = make(map[*client]struct{})
	s.mu.Unlock()

	if listener == nil {
		return nil
	}
	err := listener.Close()
	_ = os.Remove(s.dir.BridgeSocketPath())
	return err
}

// Broadcast writes outside the lock, so a stalled peer cannot block the others.
//
//wails:ignore
func (s *Extension) Broadcast(payload []byte) {
	s.mu.Lock()
	clients := make([]*client, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.Unlock()

	for _, c := range clients {
		_ = c.write(payload)
	}
}

func (s *Extension) serve(conn net.Conn) {
	defer conn.Close()

	c := &client{conn: conn}
	hello, _ := json.Marshal(HelloFrame{Type: "hello", App: s.build.Slug, Version: s.build.Version})
	if err := c.write(hello); err != nil {
		return
	}

	s.mu.Lock()
	s.clients[c] = struct{}{}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		remaining := 0
		for other := range s.clients {
			if other.heard {
				remaining++
			}
		}
		heard := c.heard
		if heard && remaining == 0 {
			s.state = CaptureState{}
		}
		s.mu.Unlock()

		if heard && remaining == 0 {
			s.capture.ClientGone()
		}
	}()

	for {
		msg, err := readFrame(conn)
		if err != nil {
			return
		}
		if s.dispatch(msg) {
			s.mu.Lock()
			c.heard = true
			s.mu.Unlock()
		}
	}
}

// remember keeps what the extension last said about itself.
func (s *Extension) remember(state CaptureState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
}

// Status reports the connected browser. A client that never spoke is the popup probing the socket,
// not a connection.
func (s *Extension) Status() ExtensionStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		if c.heard {
			return ExtensionStatus{Connected: true, State: s.state}
		}
	}
	return ExtensionStatus{}
}

// TakeTab returns and clears the browser tab whose history the window was asked for, zero for none.
func (s *Extension) TakeTab() int {
	return s.capture.window.TakeTab()
}

// dispatch reports whether the frame was one the extension sends; only those mark a peer as heard.
func (s *Extension) dispatch(msg []byte) bool {
	var envelope struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(msg, &envelope); err != nil {
		return false
	}

	switch envelope.Type {
	case "request":
		var req CapturedRequest
		if json.Unmarshal(msg, &req) != nil {
			return false
		}
		s.capture.Captured(req)
	case "state":
		var st CaptureState
		if json.Unmarshal(msg, &st) != nil {
			return false
		}
		s.remember(st)
		s.capture.StateChanged(st)
	case "focus":
		var fr FocusRequest
		if json.Unmarshal(msg, &fr) != nil {
			return false
		}
		s.capture.FocusRequested(fr)
	case "filters":
		var ff FiltersFrame
		if json.Unmarshal(msg, &ff) != nil {
			return false
		}
		s.capture.FiltersChanged(ff.Filters)
		s.Broadcast(msg)
	default:
		return false
	}
	return true
}

// readFrame reads the native messaging format: a 4-byte little-endian length, then the JSON.
func readFrame(r io.Reader) ([]byte, error) {
	var size uint32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return nil, err
	}
	if size > maxFrame {
		return nil, fmt.Errorf("a %d-byte frame", size)
	}
	msg := make([]byte, size)
	_, err := io.ReadFull(r, msg)
	return msg, err
}

func writeFrame(w io.Writer, payload []byte) error {
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame, uint32(len(payload)))
	copy(frame[4:], payload)
	_, err := w.Write(frame)
	return err
}
