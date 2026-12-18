package outbox

import (
	"encoding/json"
	"errors"
	"os"

	"afterbaud-companion/internal/ledger"
	"afterbaud-companion/internal/profile"
	"afterbaud-companion/internal/report"
)

type Status struct {
	Day    string `json:"day"`
	Filed  int    `json:"filed"`
	Total  int    `json:"total"`
	Reason string `json:"reason,omitempty"`
}

type attempt struct {
	Count  int
	Prefix string
}

type entry struct {
	Status
	Plan    string
	Pending *attempt
}

// One lock covers all characters and visit IDs sharing a daily quota.
// Never let a second local visit claim a pending visit's receipt.
type mailbox struct {
	Binding string
	Entries map[string]*entry
	dir     *os.File
	current *entry
}

const file = "outbox.v1"

func digest(v any) string {
	data, _ := json.Marshal(v)
	return ledger.Digest(data)
}

func open(p profile.Profile, id string, v report.Visit, plan report.Plan) (*mailbox, error) {
	binding := digest([4]string{p.BoardID, p.AccountID, v.Game, v.Day})
	dir, err := ledger.Open("outbox", binding)
	if err != nil {
		return nil, err
	}
	box := &mailbox{dir: dir, Binding: binding, Entries: map[string]*entry{}}
	if err := box.load(binding, digest(id), v, plan); err != nil {
		dir.Close()
		return nil, err
	}
	return box, nil
}

func (m *mailbox) load(binding, key string, v report.Visit, plan report.Plan) error {
	data, err := ledger.Read(m.dir, file)
	if err != nil {
		return err
	}
	invalid := errors.New("invalid or mismatched report outbox")
	if data != nil && (json.Unmarshal(data, m) != nil || m.Binding != binding || m.Entries == nil) {
		return invalid
	}
	for _, e := range m.Entries {
		if e == nil || e.Day != v.Day || e.Total < 1 || e.Filed < 0 || e.Filed > min(e.Total, report.DailyLimit) {
			return invalid
		}
		if a := e.Pending; a != nil && (e.Filed == e.Total || a.Count < 0 || a.Count >= report.DailyLimit) {
			return invalid
		}
	}
	total := len(plan.Parts) + plan.Pending
	hash := digest(plan)
	e := m.Entries[key]
	if e == nil {
		e = &entry{Status: Status{Day: v.Day, Total: total}, Plan: hash}
		m.Entries[key] = e
	} else if e.Plan != hash || e.Total != total {
		return invalid
	}
	m.current = e
	return nil
}

func (m *mailbox) save() error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return ledger.Write(m.dir, file, data)
}
