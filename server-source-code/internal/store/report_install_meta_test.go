package store

import (
	"encoding/json"
	"testing"
)

func TestInstalledAtColumn(t *testing.T) {
	for in, want := range map[string]string{
		"2025-03-04":                "2025-03-04 00:00:00",
		"2025-03-04T05:06:07Z":      "2025-03-04 05:06:07",
		"2025-03-04T05:06:07+02:00": "2025-03-04 03:06:07",
		"0001-01-01":                "",
		"9999-12-31":                "",
		"yesterday":                 "",
		"":                          "",
	} {
		if got := installedAtColumn(in); got != want {
			t.Errorf("installedAtColumn(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHostPackagesPayloadCarriesInstallMeta(t *testing.T) {
	b, err := buildHostPackagesPayload("h", []ReportPackage{{Name: "bash", InstalledAt: "2025-03-04", Publisher: "Debian"}}, map[string]string{"bash": "p"}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	if rows[0]["installed_at"] != "2025-03-04 00:00:00" || rows[0]["publisher"] != "Debian" {
		t.Errorf("row = %v", rows[0])
	}
}
