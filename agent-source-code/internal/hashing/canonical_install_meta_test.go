package hashing

import (
	"testing"

	"patchmon-agent/pkg/models"
)

// Same value the server's TestCanonicalPackagesHashInstallMeta pins.
const installMetaFixtureHash = "a4f75e879c21a988091aca92ec0e54d78cf648e001b94e00b2a7e78186c00238"

func TestPackagesHashInstallMeta(t *testing.T) {
	row := models.Package{Name: "7-Zip", CurrentVersion: "24.08", InstalledAt: "2025-03-04", Publisher: "Igor Pavlov"}
	got, err := PackagesHash([]models.Package{row})
	if err != nil {
		t.Fatal(err)
	}
	if got != installMetaFixtureHash {
		t.Fatalf("hash = %s, server pins %s", got, installMetaFixtureHash)
	}
}
