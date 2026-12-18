package feedback

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const snapshot = ".activity.json"

func privateRoot(root string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return errors.New("choose an absolute, clean -root path for the SysOp")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("use a private SysOp directory (0700)")
	}
	path, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	// Player profiles and all their local state live in this tree.
	config, err := os.UserConfigDir()
	if err == nil {
		dir := filepath.Join(config, "afterbaud-companion")
		if resolved, e := filepath.EvalSymlinks(dir); e == nil {
			dir = resolved
		}
		if rel, e := filepath.Rel(dir, path); e == nil && filepath.IsLocal(rel) {
			return errors.New("keep SysOp reports outside player storage")
		}
	}
	return nil
}

// Load accepts only a private snapshot containing ordered, verified dates.
// The reporting step must still treat every free-text field as untrusted.
func Load(root string) (Batch, error) {
	if err := privateRoot(root); err != nil {
		return Batch{}, err
	}
	path := filepath.Join(root, snapshot)
	info, err := os.Lstat(path)
	if err != nil {
		return Batch{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return Batch{}, errors.New("need a private activity snapshot (0600)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Batch{}, err
	}
	var b Batch
	invalid := errors.New("invalid activity snapshot")
	if json.Unmarshal(data, &b) != nil || strings.TrimSpace(b.BoardID) == "" || b.PulledAt.IsZero() {
		return Batch{}, invalid
	}
	today, err := date(b.Today)
	if err != nil {
		return Batch{}, invalid
	}
	oldest := today.AddDate(0, 0, -29).Format(time.DateOnly)
	prev := ""
	for _, d := range b.Days {
		if d.Day <= prev || d.Day < oldest || d.Day > b.Today || !d.valid() {
			return Batch{}, invalid
		}
		prev = d.Day
	}
	return b, nil
}

func save(root string, b Batch) error {
	tmp, err := os.CreateTemp(root, ".activity-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(b)
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(tmp.Name(), filepath.Join(root, snapshot))
}
