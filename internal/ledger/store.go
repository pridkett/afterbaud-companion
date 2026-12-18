// Package ledger stores a checksummed record under an exclusive local
// directory lock. Callers provide a hashed binding and a fixed namespace.
package ledger

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"afterbaud-companion/internal/profile"
)

var ErrBusy = errors.New("another writer holds this ledger")

const (
	staging = ".actions.tmp"
	maxSize = 256 << 10
)

func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func Open(namespace, binding string) (*os.File, error) {
	base, err := profile.Dir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(base, namespace+"-"+binding)
	return open(path, true)
}

// Snapshot reads only the last atomic publication. A monitoring client
// must never acquire a writer lock or delete a writer's staged proposal.
func Snapshot(namespace, binding, published string) ([]byte, error) {
	base, err := profile.Dir()
	if err != nil {
		return nil, err
	}
	dir, err := open(filepath.Join(base, namespace+"-"+binding), false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return Read(dir, published)
}

func open(path string, writer bool) (*os.File, error) {
	if writer {
		if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("need a private ledger directory (0700)")
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if !writer {
		return dir, nil
	}
	if err := lock(dir); err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

func lock(dir *os.File) error {
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrBusy
		}
		return err
	}
	parent, err := os.Open(filepath.Dir(dir.Name()))
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := parent.Sync(); err != nil {
		return err
	}
	// A killed writer may have staged a proposal or receipt without publishing.
	if err := os.Remove(filepath.Join(dir.Name(), staging)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func Read(dir *os.File, published string) ([]byte, error) {
	path := filepath.Join(dir.Name(), published)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, errors.New("need a private ledger file (0600)")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	sum, data, ok := bytes.Cut(raw, []byte("\n"))
	if err != nil || len(raw) > maxSize || !ok || string(sum) != Digest(data) {
		return nil, errors.New("invalid ledger checksum")
	}
	return data, nil
}

// Write syncs the staged file and the rename. After an error callers
// must close the ledger and reopen before making further decisions.
func Write(dir *os.File, published string, data []byte) error {
	raw := append([]byte(Digest(data)+"\n"), data...)
	if len(raw) > maxSize {
		return errors.New("oversized ledger")
	}
	path := filepath.Join(dir.Name(), staging)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(dir.Name(), published)); err != nil {
		return err
	}
	return dir.Sync()
}
