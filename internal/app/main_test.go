package app

import (
	"os"
	"testing"
	"time"

	"keepsake/internal/fsretry"
	"keepsake/internal/region"
	"keepsake/internal/update"
)

// TestMain reads every fixture in full, even straight after a fresh
// checkout gave the files new times: these tests do not simulate Firestorm
// still writing a file (the update package tests do that).
//
// The computer's region is "not known" (v0.23.0), so dates read the same
// on every computer that runs the tests.
func TestMain(m *testing.M) {
	update.Grace = 0
	fsretry.Waits = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond} // folders made read-only stay so
	region.Override(region.Info{})
	os.Exit(m.Run())
}
