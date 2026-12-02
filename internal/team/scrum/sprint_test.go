package scrum

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func TestSprintDates_FusoDoTime(t *testing.T) {
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	if s, e := SprintDates(now, sp, 14); s != "2026-11-30" || e != "2026-12-13" {
		t.Errorf("São Paulo: %s %s", s, e)
	}
	if s, e := SprintDates(now, time.UTC, 14); s != "2026-12-01" || e != "2026-12-14" {
		t.Errorf("UTC: %s %s", s, e)
	}
}
