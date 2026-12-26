package server

import (
	"os"
	"testing"

	"keepsake/internal/region"
	"keepsake/internal/update"
)

// TestMain reads every fixture in full, even straight after a fresh
// checkout gave the files new times: these tests do not simulate Firestorm
// still writing a file (the update package tests do that).
//
// The computer's region is "not known" unless a test says otherwise
// (v0.23.0), so the page is served the same on every computer.
func TestMain(m *testing.M) {
	update.Grace = 0
	region.Override(region.Info{})
	os.Exit(m.Run())
}
