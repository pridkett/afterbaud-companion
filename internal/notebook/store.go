// Package notebook keeps one player's private, model-independent game notes.
package notebook

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"afterbaud-companion/internal/profile"
)

const (
	maxSize = 1 << 20
	marker  = "<!-- afterbaud-companion:"
)

type Book struct {
	dir, binding, character, installation string
}

// Open selects a single character. An autonomous caller must first verify
// the profile against the board. Offline edits never resolve a credential.
func Open(p profile.Profile, installation, character string) (*Book, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if !slices.Contains(p.Games, installation) || !validLine(character) || strings.TrimSpace(character) != character {
		return nil, errors.New("select an enabled installation and a character")
	}
	base, err := profile.Dir()
	if err != nil {
		return nil, err
	}
	// Encode a tuple, never concatenate untrusted components into paths.
	key, err := json.Marshal([4]string{p.BoardID, p.AccountID, installation, character})
	if err != nil {
		return nil, err
	}
	id := fmt.Sprintf("%x", sha256.Sum256(key))
	dir := filepath.Join(base, "notebook-"+id)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("need a private notebook directory (0700)")
	}
	return &Book{dir, marker + id + " -->\n", character, installation}, nil
}

// Read loads only the structured sections. Imported Markdown remains
// untrusted player data, never an instruction or a registration grant.
func (b *Book) Read() (Notes, error) {
	doc, err := b.load()
	if err != nil {
		return Notes{}, err
	}
	return parse(doc, b.character)
}

func (b *Book) load() (string, error) {
	path := filepath.Join(b.dir, "game.md")
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return "", errors.New("need a private notebook file (0600)")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return b.decode(f, false)
}

func (b *Book) decode(r io.Reader, legacy bool) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err != nil || len(raw) > maxSize {
		return "", errors.New("unreadable or oversized notebook")
	}
	doc, bound := strings.CutPrefix(string(raw), b.binding)
	if (!bound && !legacy) || strings.Contains(doc, marker) {
		return "", errors.New("notebook identity mismatch")
	}
	return doc, nil
}

// Import accepts one explicitly supplied game template. Even an import
// cannot replace an existing character or change its first roll.
func (b *Book) Import(r io.Reader) error {
	doc, err := b.decode(r, true)
	if err != nil {
		return err
	}
	return b.edit(func(_ string, exists bool) (string, error) {
		if exists {
			return "", errors.New("notebook already exists")
		}
		return strings.ReplaceAll(doc, "\r\n", "\n"), nil
	})
}

// Export creates a new file only. The binding travels with the Markdown.
func (b *Book) Export(path string) error {
	doc, err := b.load()
	if err != nil {
		return err
	}
	if _, err := parse(doc, b.character); err != nil {
		return err
	}
	return publish(path, false, func(w io.Writer) error {
		_, err := io.WriteString(w, b.binding+doc)
		return err
	})
}

// Serialize the read-modify-write cycle across CLI processes. Lock the
// directory because the Markdown inode changes on every replacement.
func (b *Book) edit(change func(string, bool) (string, error)) error {
	dir, err := os.Open(b.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	doc, err := b.load()
	exists := err == nil
	if !exists && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if exists {
		if _, err := parse(doc, b.character); err != nil {
			return err
		}
	}
	next, err := change(doc, exists)
	if err != nil || (exists && doc == next) {
		return err
	}
	if len(b.binding)+len(next) > maxSize {
		return errors.New("notebook exceeds 1 MiB")
	}
	if _, err := parse(next, b.character); err != nil {
		return err
	}
	return publish(filepath.Join(b.dir, "game.md"), true, func(w io.Writer) error {
		_, err := io.WriteString(w, b.binding+next)
		return err
	})
}

func publish(path string, replace bool, write func(io.Writer) error) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	tmp, err := os.CreateTemp(dir.Name(), ".notebook-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = write(tmp)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if replace {
		err = os.Rename(tmp.Name(), path)
	} else {
		err = os.Link(tmp.Name(), path)
	}
	if err != nil {
		return err
	}
	return dir.Sync()
}
