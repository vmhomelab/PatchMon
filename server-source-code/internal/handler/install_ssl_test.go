package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
)

func TestInstallSSLOptions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings *models.Settings
		query    string
		flags    string
		skip     string
	}{
		{"checks certificates by default", &models.Settings{}, "", "-sS", "false"},
		{"no settings", nil, "", "-sS", "false"},
		{"server-wide setting", &models.Settings{IgnoreSSLSelfSigned: true}, "", "-sSk", "true"},
		{"ticked for one host", &models.Settings{}, "?insecure=true", "-sSk", "true"},
		{"other values are ignored", &models.Settings{}, "?insecure=0", "-sS", "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flags, skip := installSSLOptions(tc.settings, httptest.NewRequest("GET", "/api/v1/hosts/install"+tc.query, nil))
			if flags != tc.flags || skip != tc.skip {
				t.Fatalf("got %q, %q, want %q, %q", flags, skip, tc.flags, tc.skip)
			}
		})
	}
}

func TestInstallAllowRemoteConfig(t *testing.T) {
	for query, want := range map[string]string{"": "false", "?remote_config=true": "true", "?remote_config=true%22%3Bid": "false"} {
		if got := installAllowRemoteConfig(httptest.NewRequest("GET", "/api/v1/hosts/install"+query, nil)); got != want {
			t.Errorf("%q = %q, want %q", query, got, want)
		}
	}
}
