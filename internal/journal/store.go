package journal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/policy"
)

const published = "actions.v1"

// Open selects a local single writer by stable board/account identity,
// installation and exact character. No credential or alias selects a lock.
func Open(target policy.Target) (*Journal, error) {
	ids := [4]string{target.Board, target.Account, target.Game, target.Character}
	for _, id := range ids {
		if id == "" || !utf8.ValidString(id) || strings.TrimSpace(id) != id {
			return nil, errors.New("need a board, account, installation and character")
		}
	}

	key, _ := json.Marshal(ids)
	binding := ledger.Digest(key)
	dir, err := ledger.Open("journal", binding)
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
	data, err := ledger.Read(j.dir, published)
	if err != nil {
		return err
	}
	if data == nil {
		j.current.Store(&state{Binding: binding})
		return nil
	}
	var s state
	if json.Unmarshal(data, &s) != nil || s.Binding != binding || len(s.Receipts) > history ||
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
	return ledger.Write(j.dir, published, data)
}
