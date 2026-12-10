package account

import (
	"testing"
	"time"
)

func TestComputeInvoiceMonth(t *testing.T) {
	d1 := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	if got := ComputeInvoiceMonth(d1, 10); got != "2026-12" {
		t.Fatalf("expected 2026-12, got %s", got)
	}
	d2 := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if got := ComputeInvoiceMonth(d2, 10); got != "2027-01" {
		t.Fatalf("expected 2027-01, got %s", got)
	}
}
