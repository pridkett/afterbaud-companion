package journal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"afterbaud-companion/internal/policy"
	"afterbaud-companion/internal/profile"
)

const (
	published = "actions.v1"
	staging   = ".actions.tmp"
	maxSize   = 256 << 10
)

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Open selects a local single writer by stable board/account identity,
// installation and exact character. No credential or alias selects a lock.
func Open(target policy.Target) (*Journal, error) {
	ids := [4]string{target.Board, target.Account, target.Game, target.Character}
	for _, id := range ids {
		if id == "" || !utf8.ValidString(id) || strings.TrimSpace(id) != id {
			return nil, errors.New("need a board, account, installation and character")
		}
	}
	base, err := profile.Dir()
	if err != nil {
		return nil, err
	}
	key, _ := json.Marshal(ids)
	binding := digest(key)
	path := filepath.Join(base, "journal-"+binding)
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("need a private journal directory (0700)")
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	j := &Journal{target: target, dir: dir}
	if err := j.load(binding); err != nil {
		dir.Close()
		return nil, err
	}
	return j, nil
}

func (j *Journal) load(binding string) error {
	if err := syscall.Flock(int(j.dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return ErrBusy
		}
		return err
	}
	parent, err := os.Open(filepath.Dir(j.dir.Name()))
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := parent.Sync(); err != nil {
		return err
	}
	// A killed writer may have staged a proposal or receipt without publishing.
	if err := os.Remove(filepath.Join(j.dir.Name(), staging)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	path := filepath.Join(j.dir.Name(), published)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		j.current.Store(&state{Binding: binding})
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("need a private journal file (0600)")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	sum, data, ok := bytes.Cut(raw, []byte("\n"))
	var s state
	if err != nil || len(raw) > maxSize || !ok || string(sum) != digest(data) ||
		json.Unmarshal(data, &s) != nil || s.Binding != binding || len(s.Receipts) > history ||
		(s.Pending == nil) != s.Started.IsZero() || (s.Pending != nil && !s.Pending.valid()) {
		return errors.New("invalid or mismatched journal, review before continuing")
	}
	for _, receipt := range s.Receipts {
		hash, err := hex.DecodeString(receipt.Digest)
		if err != nil || len(hash) != sha256.Size || receipt.At.IsZero() || !receipt.Outcome.final() {
			return errors.New("invalid journal receipt, review before continuing")
		}
	}
	j.current.Store(&s)
	return nil
}

// A failed directory sync may leave either version visible. Never allow a
// subsequent write based on our in-memory view in that case.
func (j *Journal) publish(next state) error {
	if err := j.save(next); err != nil {
		j.close()
		return errors.Join(errUnavailable, err)
	}
	j.current.Store(&next)
	return nil
}

func (j *Journal) save(next state) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	raw := append([]byte(digest(data)+"\n"), data...)
	if len(raw) > maxSize {
		return errors.New("oversized journal")
	}
	path := filepath.Join(j.dir.Name(), staging)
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
	if err := os.Rename(path, filepath.Join(j.dir.Name(), published)); err != nil {
		return err
	}
	return j.dir.Sync()
}
