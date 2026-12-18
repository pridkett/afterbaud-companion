package report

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
	"unicode/utf8"

	"afterbaud-companion/internal/profile"
)

type Policy string

const (
	Preview  Policy = "preview"
	File     Policy = "file"
	MaxBytes        = 4 << 20
)

type draft struct {
	Binding string `json:"binding"`
	Visit   Visit  `json:"visit"`
	Policy  Policy `json:"policy"`
}

// One opaque visit ID per board and account. Never use a console token
// for id. Profile names and keys may change without losing a draft.
func location(p profile.Profile, id string) (string, string, error) {
	if err := p.Validate(); err != nil {
		return "", "", err
	}
	if id == "" || len(id) > 128 || !utf8.ValidString(id) || strings.TrimSpace(id) != id || strings.ContainsFunc(id, forbidden) {
		return "", "", errors.New("choose a local visit ID up to 128 bytes")
	}
	root, err := profile.Dir()
	if err != nil {
		return "", "", err
	}
	key, err := json.Marshal([3]string{p.BoardID, p.AccountID, id})
	if err != nil {
		return "", "", err
	}
	binding := fmt.Sprintf("%x", sha256.Sum256(key))
	return filepath.Join(root, "report-"+binding+".json"), binding, nil
}

func (d draft) validate(p profile.Profile) error {
	if !slices.Contains(p.Games, d.Visit.Game) || (d.Policy != File && d.Policy != Preview) {
		return errors.New("select an enabled game and a valid report policy")
	}
	_, err := d.Visit.Build(0)
	return err
}

// Save retains all observations regardless of quota. Reusing an ID cannot
// replace another visit or silently change what was approved.
func Save(p profile.Profile, id string, v Visit, policy Policy) error {
	path, binding, err := location(p, id)
	if err != nil {
		return err
	}
	d := draft{binding, v, policy}
	if err := d.validate(p); err != nil {
		return err
	}
	return d.publish(path, false)
}

// Approve authorizes the immutable visit under this ID for later filing.
// This does not send anything or establish that the board saved it.
func Approve(p profile.Profile, id string) error {
	v, policy, err := Load(p, id)
	if err != nil || policy == File {
		return err
	}
	path, binding, err := location(p, id)
	if err != nil {
		return err
	}
	return (draft{binding, v, File}).publish(path, true)
}

func (d draft) publish(path string, replace bool) error {
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > MaxBytes {
		return errors.New("report exceeds 4 MiB")
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	tmp, err := os.CreateTemp(dir.Name(), ".report-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Serialize publication across local writers. A single rename leaves a
	// complete single-link file even if the process dies immediately after.
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	if !replace {
		if _, err := os.Lstat(path); err == nil {
			return errors.New("visit already saved, use report show")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return dir.Sync()
}

func Load(p profile.Profile, id string) (Visit, Policy, error) {
	path, binding, err := location(p, id)
	if err != nil {
		return Visit{}, "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Visit{}, "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() > MaxBytes {
		return Visit{}, "", errors.New("need a private report file (0600) up to 4 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return Visit{}, "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	var d draft
	if err != nil || len(raw) > MaxBytes || !utf8.Valid(raw) || json.Unmarshal(raw, &d) != nil || d.Binding != binding || d.validate(p) != nil {
		return Visit{}, "", errors.New("invalid report or disabled installation")
	}
	return d.Visit, d.Policy, nil
}
