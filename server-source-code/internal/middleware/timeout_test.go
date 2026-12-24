package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A slow handler on a listed path must outlive both the general timeout and the
// server's ReadTimeout.
func TestTimeoutLongerPath(t *testing.T) {
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(400 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		}
	})
	srv := httptest.NewUnstartedServer(Timeout(100*time.Millisecond, map[string]time.Duration{"/slow": 5 * time.Second})(slow))
	srv.Config.ReadTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()

	for path, want := range map[string]int{"/slow": http.StatusOK, "/other": http.StatusGatewayTimeout} {
		resp, err := http.Post(srv.URL+path, "application/json", http.NoBody)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: status = %d, want %d", path, resp.StatusCode, want)
		}
	}
}
