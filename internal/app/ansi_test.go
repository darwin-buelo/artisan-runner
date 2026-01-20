package app

import "testing"

func TestSanitizeOutput_StripsANSICodes(t *testing.T) {
	in := "\x1b[37;44m INFO \x1b[39;49m Processing jobs from the \x1b[1m[incomingShipment]\x1b[22m queue.\n"
	got := sanitizeOutput(in)
	want := " INFO  Processing jobs from the [incomingShipment] queue.\n"
	if got != want {
		t.Fatalf("sanitizeOutput mismatch:\nIN:   %q\nGOT:  %q\nWANT: %q", in, got, want)
	}
}
