// Package filesystem is an ObjectStorage on the local filesystem (dev profile).
//
// Layout: <root>/<tenant_id>/<key>.
package filesystem

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"docmind/server/internal/adapters/storage"
	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

type Storage struct {
	root string
}

var _ ports.ObjectStorage = (*Storage)(nil)

// New creates the root folder if needed.
func New(root string) (*Storage, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, err
	}
	return &Storage{root: abs}, nil
}

func (s *Storage) path(tc ports.TC, key string, prefix bool) (string, error) {
	var (
		clean string
		err   error
	)
	if prefix {
		clean, err = storage.ValidatePrefix(key)
	} else {
		clean, err = storage.ValidateKey(key)
	}
	if err != nil {
		return "", err
	}
	base := filepath.Join(s.root, tc.TenantID.String())
	p := filepath.Join(base, filepath.FromSlash(clean))
	if !strings.HasPrefix(p, base+string(filepath.Separator)) {
		return "", domain.InvalidArgument("Invalid object key '%s'.", key)
	}
	return p, nil
}

func (s *Storage) Put(_ context.Context, tc ports.TC, key string, data []byte, _ string) error {
	p, err := s.path(tc, key, false)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (s *Storage) Get(_ context.Context, tc ports.TC, key string) ([]byte, error) {
	p, err := s.path(tc, key, false)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, domain.NotFound("Object '%s' does not exist.", key)
	}
	return data, err
}

func (s *Storage) Delete(_ context.Context, tc ports.TC, key string) error {
	p, err := s.path(tc, key, false)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Storage) DeletePrefix(_ context.Context, tc ports.TC, prefix string) (int, error) {
	dir, err := s.path(tc, prefix, true)
	if err != nil {
		return 0, err
	}
	count := 0
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			count++
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return count, os.RemoveAll(dir)
}
