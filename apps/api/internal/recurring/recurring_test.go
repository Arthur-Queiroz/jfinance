package recurring

import (
	"testing"
	"time"
)

func TestFifthBusinessDay(t *testing.T) {
	// Jan 2026: Jan 1 is holiday (Thu).
	// Business days: Jan 2 (Fri, #1), Jan 5 (Mon, #2), Jan 6 (Tue, #3), Jan 7 (Wed, #4), Jan 8 (Thu, #5).
	got := FifthBusinessDay(2026, time.January)
	if got.Format("2006-01-02") != "2026-01-08" {
		t.Fatalf("expected 2026-01-08, got %s", got.Format("2006-01-02"))
	}

	// Dec 2026: Dec 1 (Tue, #1), 2 (#2), 3 (#3), 4 (#4), 7 (Mon, #5).
	got2 := FifthBusinessDay(2026, time.December)
	if got2.Format("2006-01-02") != "2026-12-07" {
		t.Fatalf("expected 2026-12-07, got %s", got2.Format("2006-01-02"))
	}
}
