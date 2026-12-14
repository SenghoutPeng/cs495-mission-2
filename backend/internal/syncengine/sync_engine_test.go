package syncengine

import "testing"

func TestDecideFileAction(t *testing.T) {
	const sum = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const bad = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	if got := DecideFileAction(true, sum, false, "", true, sum, true); got != DecisionEnforceTombstone {
		t.Fatalf("expected DecisionEnforceTombstone, got %s", got)
	}
	if got := DecideFileAction(true, sum, false, "", false, "", true); got != DecisionInSync {
		t.Fatalf("expected DecisionInSync for clean tombstone, got %s", got)
	}
	if got := DecideFileAction(false, sum, true, sum, true, sum, true); got != DecisionInSync {
		t.Fatalf("expected DecisionInSync, got %s", got)
	}
	if got := DecideFileAction(false, sum, true, sum, false, "", true); got != DecisionRepairSecondary {
		t.Fatalf("expected DecisionRepairSecondary when missing on secondary, got %s", got)
	}
	if got := DecideFileAction(false, sum, true, sum, true, bad, true); got != DecisionRepairSecondary {
		t.Fatalf("expected DecisionRepairSecondary on checksum mismatch, got %s", got)
	}
	if got := DecideFileAction(false, sum, false, "", true, sum, false); got != DecisionHealPrimary {
		t.Fatalf("expected DecisionHealPrimary from secondary, got %s", got)
	}
	if got := DecideFileAction(false, sum, true, bad, false, "", true); got != DecisionHealPrimary {
		t.Fatalf("expected DecisionHealPrimary from archive, got %s", got)
	}
	if got := DecideFileAction(false, sum, false, "", false, "", false); got != DecisionMissingEverywhere {
		t.Fatalf("expected DecisionMissingEverywhere, got %s", got)
	}
}

