package night

import (
	"errors"
	"time"
	_ "time/tzdata"
)

type Schedule struct {
	zone *time.Location
	at   string
}

func Daily(zone, at string) (Schedule, error) {
	loc, err := time.LoadLocation(zone)
	_, bad := time.Parse("15:04", at)
	if zone == "" || zone == "Local" || err != nil || len(at) != 5 || bad != nil {
		return Schedule{}, errors.New("use an explicit IANA zone and local HH:MM")
	}
	return Schedule{loc, at}, nil
}

// Due catches up once on the same local date. A missing wall time runs
// after the gap. A repeated hour or backward clock cannot replay a date.
func (s Schedule) Due(now time.Time, last string) string {
	local := now.In(s.zone)
	date := local.Format(time.DateOnly)
	if date > last && local.Format("15:04") >= s.at {
		return date
	}
	return ""
}
