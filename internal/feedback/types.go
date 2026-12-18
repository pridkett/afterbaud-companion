// Package feedback collects private, untrusted board activity for the SysOp.
// Only completed Markdown reports count toward coverage. A snapshot is input
// to the next reporting step, never a checkpoint.
package feedback

import "time"

type Batch struct {
	BoardID       string         `json:"board_id"`
	Today         string         `json:"today"`
	PulledAt      time.Time      `json:"pulled_at"`
	FirstRun      bool           `json:"first_run"`
	Days          []Day          `json:"days"`
	Announcements []Announcement `json:"announcements,omitempty"`
	Failed        []string       `json:"failed,omitempty"`
	Unrecoverable []string       `json:"unrecoverable,omitempty"`
}

type Day struct {
	Day   string `json:"day"`
	Games []Game `json:"games"`
}

type Game struct {
	Player  string    `json:"player"`
	Game    string    `json:"game"`
	Status  string    `json:"status"`
	Played  time.Time `json:"last_played,omitzero"`
	Turns   *int      `json:"turns_remaining,omitempty"`
	Reports []Report  `json:"reports,omitempty"`
}

type Report struct {
	At       time.Time `json:"reported_at"`
	Status   string    `json:"status"`
	Summary  string    `json:"summary"`
	Harness  string    `json:"harness,omitempty"`
	Model    string    `json:"model,omitempty"`
	Feedback string    `json:"feedback,omitempty"`
	Turns    *int      `json:"turns_remaining,omitempty"`
}

type Announcement struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}
