package util

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// errAny stands for a failed lookup, which must not look like ErrNoRelease.
var errAny = errors.New("any failure")

func TestLatestRelease(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    string
		wantErr error
	}{
		{"highest version, not the newest push", 200, `{"results":[{"name":"dev"},{"name":"latest"},{"name":"2.2.9"},{"name":"2.10.0"},{"name":"2.11.0-dev.3"}]}`, "2.10.0", nil},
		{"only dev tags", 200, `{"results":[{"name":"dev"}]}`, "", ErrNoRelease},
		{"no image yet", 404, `{"message":"object not found"}`, "", ErrNoRelease},
		{"not JSON", 200, `<html>`, "", errAny},
		{"registry down", 503, ``, "", errAny},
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
				if got != tt.want || (err != nil) != (tt.wantErr != nil) ||
					errors.Is(err, ErrNoRelease) != errors.Is(tt.wantErr, ErrNoRelease) {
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
