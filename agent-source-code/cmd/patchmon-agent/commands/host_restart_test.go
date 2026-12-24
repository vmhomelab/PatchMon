package commands

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestUnixRestartCommand(t *testing.T) {
	only := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, n := range names {
				if n == name {
					return "/sbin/" + n, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	for want, look := range map[string]func(string) (string, error){
		"/sbin/shutdown -r now": only("shutdown", "reboot"),
		"/sbin/reboot":          only("reboot"),
		"":                      only(),
	} {
		got, err := unixRestartCommand(look)
		if strings.Join(got, " ") != want || (err != nil) != (want == "") {
			t.Errorf("command = %q, %v, want %q", got, err, want)
		}
	}
}

func TestRestartTimer(t *testing.T) {
	restarted := make(chan struct{}, 1)
	restart := func() error { restarted <- struct{}{}; return nil }
	idle := func() {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); unixRestartPending.Load(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the timer did not end")
			}
		}
	}

	if err := startRestartTimer(20*time.Millisecond, restart); err != nil {
		t.Fatal(err)
	}
	if err := startRestartTimer(0, restart); err == nil {
		t.Error("a second restart was scheduled")
	}
	idle()
	if len(restarted) != 1 {
		t.Fatal("the host was not restarted")
	}
	<-restarted

	end, _ := beginPatchRun()
	defer end()
	if err := startRestartTimer(0, restart); err != nil {
		t.Fatal(err)
	}
	idle()
	if len(restarted) != 0 {
		t.Error("restarted during a patch run")
	}
}
