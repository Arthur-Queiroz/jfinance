package transaction

import "testing"

func TestSplitInstallments(t *testing.T) {
	parts := SplitInstallments(10000, 3)
	if len(parts) != 3 {
		t.Fatalf("expected 3 parts, got %d", len(parts))
	}
	if parts[0] != 3334 || parts[1] != 3333 || parts[2] != 3333 {
		t.Fatalf("unexpected split: %v", parts)
	}
	sum := parts[0] + parts[1] + parts[2]
	if sum != 10000 {
		t.Fatalf("sum mismatch: %d", sum)
	}
}
