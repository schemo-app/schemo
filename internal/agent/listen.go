package agent

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"schemo/internal/platform"
)

// listenPrivate opens a socket only this user can reach. It refuses one another running copy still
// answers on, and clears one left by a crash.
func listenPrivate(dir platform.DataDir, path string) (net.Listener, error) {
	if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
		_ = conn.Close()
		return nil, fmt.Errorf("another copy of the app is listening on %s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("clearing %s: %w", path, err)
	}
	if err := dir.Create(); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		log.Printf("[agent] %s could not be made private: %v", path, err)
	}
	return listener, nil
}
