package storage

import (
	"fmt"
	"os"
	"time"
)

// WithFileLock serializes a short filesystem mutation across Packrat processes.
func WithFileLock(lockPath, resource string, fn func() error) error {
	const (
		pollInterval = 50 * time.Millisecond
		lockTimeout  = 10 * time.Second
	)
	deadline := time.Now().Add(lockTimeout)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			defer os.Remove(lockPath)
			return fn()
		}
		if !os.IsExist(err) {
			return fmt.Errorf("acquiring %s lock: %w", resource, err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s lock %s held for more than %s; remove it manually if no other packrat process is running", resource, lockPath, lockTimeout)
		}
		time.Sleep(pollInterval)
	}
}
