package util

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLatestRelease(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    string
		wantErr bool
	}{
		{"highest version, not the newest push", 200, `{"results":[{"name":"dev"},{"name":"latest"},{"name":"2.2.9"},{"name":"2.10.0"},{"name":"2.11.0-dev.3"}]}`, "2.10.0", false},
		{"only dev tags", 200, `{"results":[{"name":"dev"}]}`, "", true},
		{"no image yet", 404, `{"message":"object not found"}`, "", true},
		{"not JSON", 200, `<html>`, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			c := &releaseChecker{url: srv.URL, client: srv.Client()}
			for range 2 {
				got, err := c.latest(context.Background())
				if got != tt.want || (err != nil) != tt.wantErr {
					t.Fatalf("latest() = %q, %v; want %q, error %v", got, err, tt.want, tt.wantErr)
				}
			}
			if calls != 1 {
				t.Errorf("asked the registry %d times, want 1", calls)
			}
		})
	}
}

// A page that was closed early must not leave a failure in the cache.
func TestLatestReleaseCanceledIsNotCached(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"name":"2.3.0"}]}`))
	}))
	defer srv.Close()
	c := &releaseChecker{url: srv.URL, client: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.latest(ctx); err == nil {
		t.Fatal("want an error for a canceled request")
	}
	if got, err := c.latest(context.Background()); err != nil || got != "2.3.0" {
		t.Fatalf("latest() = %q, %v; want 2.3.0", got, err)
	}
}
