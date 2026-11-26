// Package blob abstracts object storage for uploaded files. The filesystem
// driver backs the embedded development profile; an S3-compatible driver plugs
// into the same interface for production.
package blob

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotFound reports a missing object.
var ErrNotFound = errors.New("object not found")

// Store persists opaque file objects addressed by a caller-provided key.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// FSStore stores objects below a root directory with 0700/0600 permissions.
type FSStore struct {
	root string
}

// NewFSStore builds a filesystem store rooted at dir.
func NewFSStore(dir string) (*FSStore, error) {
	root := strings.TrimSpace(dir)
	if root == "" {
		return nil, errors.New("blob storage directory is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, errors.New("could not resolve the blob storage directory")
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, errors.New("could not create the blob storage directory")
	}
	return &FSStore{root: absolute}, nil
}

// objectPath validates the key and returns its absolute path.
func (s *FSStore) objectPath(key string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(key))
	if cleaned == "" || cleaned == "." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", errors.New("invalid blob key")
	}
	target := filepath.Join(s.root, cleaned)
	if !strings.HasPrefix(target, s.root+string(os.PathSeparator)) {
		return "", errors.New("invalid blob key")
	}
	return target, nil
}

// Put writes one object atomically.
func (s *FSStore) Put(_ context.Context, key string, data []byte) error {
	target, err := s.objectPath(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return errors.New("could not create the blob directory")
	}
	temporary := target + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return errors.New("could not write the blob")
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return errors.New("could not commit the blob")
	}
	return nil
}

// Get reads one object.
func (s *FSStore) Get(_ context.Context, key string) ([]byte, error) {
	target, err := s.objectPath(key)
	if err != nil {
		return nil, err
	}
	data, readErr := os.ReadFile(target)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return nil, os.ErrNotExist
		}
		return nil, errors.New("could not read the blob")
	}
	return data, nil
}

// Delete removes one object; a missing object is not an error.
func (s *FSStore) Delete(_ context.Context, key string) error {
	target, err := s.objectPath(key)
	if err != nil {
		return err
	}
	if removeErr := os.Remove(target); removeErr != nil && !os.IsNotExist(removeErr) {
		return errors.New("could not delete the blob")
	}
	return nil
}
