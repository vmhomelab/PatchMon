package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"patchmon-agent/pkg/models"
)

func unit(id, active, sub, file string, extra ...string) string {
	load := "loaded"
	if file == "gone" {
		load, file = "not-found", ""
	}
	return strings.Join(append([]string{"Id=" + id, "Description=About " + id, "LoadState=" + load, "ActiveState=" + active,
		"SubState=" + sub, "UnitFileState=" + file, "SourcePath=", "Type=simple", "TriggeredBy="}, extra...), "\n") + "\n"
}

func fakeSystemd(units map[string]string) systemd {
	return systemd{systemctl: "systemctl", run: func(_ context.Context, _ string, args ...string) (string, error) {
		names := args[slices.Index(args, "--")+1:]
		if names[0] == "*.service" {
			names = nil
			for name := range units {
				if strings.HasSuffix(name, ".service") {
					names = append(names, name)
				}
			}
		}
		var blocks []string
		for _, n := range names {
			blocks = append(blocks, units[n])
		}
		return strings.Join(blocks, "\n"), nil
	}}
}

func TestSystemdRunning(t *testing.T) {
	m := fakeSystemd(map[string]string{
		"nginx.service":      unit("nginx.service", "active", "running", "enabled"),
		"byhand.service":     unit("byhand.service", "active", "running", "disabled"),
		"upower.service":     unit("upower.service", "active", "running", "disabled", "Type=dbus"),
		"packagekit.service": unit("packagekit.service", "active", "running", "static"),
		"run-1.service":      unit("run-1.service", "active", "running", "transient"),
		"nftables.service":   unit("nftables.service", "active", "exited", "enabled"),
		"legacy.service":     unit("legacy.service", "active", "running", "", "SourcePath=/etc/rc.d/init.d/legacy"),
		"stopped.service":    unit("stopped.service", "inactive", "dead", "enabled"),
		"broken.service":     unit("broken.service", "failed", "failed", "enabled"),
	})
	services, err := m.Running(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]bool{}
	for _, s := range services {
		got[s.Name] = [2]bool{s.KeepsRunning, s.StartsAtBoot}
		if s.DisplayName != "About "+s.Name {
			t.Errorf("display name of %s = %q", s.Name, s.DisplayName)
		}
	}
	want := map[string][2]bool{
		"nginx.service": {true, true}, "byhand.service": {true, false}, "legacy.service": {true, true},
		"upower.service": {false, false}, "packagekit.service": {false, false}, "run-1.service": {false, false},
		"nftables.service": {false, true},
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}
	for name, w := range want {
		if g, ok := got[name]; !ok || g != w {
			t.Errorf("%s = %v (listed: %v), want %v", name, g, ok, w)
		}
	}
}

func TestSystemdStates(t *testing.T) {
	m := fakeSystemd(map[string]string{
		"up":       unit("up", "active", "running", "enabled"),
		"mysql":    unit("mariadb", "active", "running", "enabled"), // an alias since an upgrade
		"failed":   unit("failed", "failed", "failed", "enabled", "TriggeredBy=open.socket"),
		"looping":  unit("looping", "activating", "auto-restart", "enabled"),
		"stopped":  unit("stopped", "inactive", "dead", "enabled", "TriggeredBy=closed.socket"),
		"disabled": unit("disabled", "inactive", "dead", "disabled"),
		"gone":     unit("gone", "inactive", "dead", "gone"),
		"masked":   unit("masked", "inactive", "dead", "masked", "LoadState=masked"),
		"idle":     unit("idle", "inactive", "dead", "enabled", "TriggeredBy=closed.socket open.socket"),

		"open.socket":   unit("open.socket", "active", "listening", "enabled"),
		"closed.socket": unit("closed.socket", "inactive", "dead", "enabled"),
	})
	want := map[string]State{
		"up": stateUp, "mysql": stateUp, "failed": models.ServiceFailed, "looping": models.ServiceRestarting, "stopped": models.ServiceStopped,
		"disabled": models.ServiceNotEnabled, "gone": models.ServiceRemoved, "masked": stateIdle, "idle": stateIdle,
	}
	var names []string
	for name := range want {
		names = append(names, name)
	}
	got, err := m.States(context.Background(), names)
	if err != nil {
		t.Fatal(err)
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s = %q, want %q", name, got[name], w)
		}
	}
}

// TestSystemdLive only reads, on machines that run systemd.
func TestSystemdLive(t *testing.T) {
	manager, err := Detect()
	if _, ok := manager.(systemd); err != nil || !ok {
		t.Skip("systemd does not run here")
	}
	services, err := manager.Running(t.Context())
	if err != nil || len(services) == 0 {
		t.Fatalf("running services: %v, %v", services, err)
	}
	if !slices.ContainsFunc(services, func(s Service) bool { return s.KeepsRunning && s.StartsAtBoot && s.DisplayName != "" }) {
		t.Errorf("no permanent service among %v", services)
	}
	states, err := manager.States(t.Context(), append(namesOf(services), "patchmon-does-not-exist.service"))
	if err != nil {
		t.Fatal(err)
	}
	up := 0
	for _, s := range services {
		if states[s.Name] == stateUp {
			up++
		}
	}
	if up < len(services)/2 || states["patchmon-does-not-exist.service"] != models.ServiceRemoved {
		t.Errorf("states = %v", states)
	}
}

func TestOpenRC(t *testing.T) {
	etc := t.TempDir()
	for _, dir := range []string{"init.d", "runlevels/default"} {
		if err := os.MkdirAll(filepath.Join(etc, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"init.d/byhand", "init.d/sshd", "runlevels/default/sshd", "runlevels/default/nginx", "runlevels/default/crond"} {
		if err := os.WriteFile(filepath.Join(etc, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := ` nginx                                                             [  started  ]
 crond                                                             [  started 00:12:22 (0)  ]
 sshd                                                              [  stopped  ]
 byhand                                                            [  stopped  ]
 php-fpm                                                           [  crashed  ]
`
	m := openRC{etc: etc, run: func(context.Context, string, ...string) (string, error) { return out, nil }}
	services, err := m.Running(t.Context())
	if err != nil || len(services) != 2 || !services[0].StartsAtBoot || !services[1].StartsAtBoot {
		t.Fatalf("running = %v, %v", services, err)
	}
	got, err := m.States(t.Context(), []string{"nginx", "crond", "sshd", "byhand", "php-fpm", "removed"})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]State{"nginx": stateUp, "crond": stateUp, "sshd": models.ServiceStopped,
		"byhand": models.ServiceNotEnabled, "php-fpm": models.ServiceFailed, "removed": models.ServiceRemoved} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
}

func TestFreeBSD(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"sshd", "nginx", "byhand"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := freeBSD{scriptDirs: []string{dir}, run: func(ctx context.Context, _ string, args ...string) (string, error) {
		switch args[0] {
		case "-e":
			return "/etc/rc.d/sshd\n/usr/local/etc/rc.d/nginx\n", nil
		case "sshd":
			return "sshd is running as pid 1.", nil
		}
		return run(ctx, "false") // a real exit code
	}}
	services, err := m.Running(t.Context())
	if err != nil || len(services) != 1 || services[0].Name != "sshd" {
		t.Fatalf("running = %v, %v", services, err)
	}
	got, err := m.States(t.Context(), []string{"sshd", "nginx", "byhand", "removed"})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]State{"sshd": stateUp, "nginx": models.ServiceStopped, "byhand": models.ServiceNotEnabled, "removed": models.ServiceRemoved} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	m.run = func(context.Context, string, ...string) (string, error) { return "", errors.New("no such command") }
	if _, err := m.States(t.Context(), []string{"sshd"}); err == nil {
		t.Error("a service command that cannot run must not look like a stopped service")
	}
}

func TestWindowsRules(t *testing.T) {
	for _, tc := range []struct {
		name            string
		kind, startType uint32
		want            bool
	}{
		{"W3SVC", 0x20, 2, true},
		{"Spooler", 0x110, 2, true},
		{"CDPUserSvc_3a4f1", 0xe0, 2, false},
		{"edgeupdate", 0x10, 2, false},
		{"GoogleUpdaterService140.0", 0x10, 2, false},
		{"msiserver", 0x10, 3, false},
	} {
		if got := winKeepsRunning(tc.name, tc.kind, tc.startType); got != tc.want {
			t.Errorf("winKeepsRunning(%s) = %v", tc.name, got)
		}
	}
	for _, tc := range []struct {
		state, exit, start uint32
		want               State
	}{
		{4, 0, 2, stateUp}, {2, 0, 2, models.ServiceRestarting}, {1, 0, 2, models.ServiceStopped}, {1, 1077, 2, models.ServiceStopped},
		{1, 1067, 2, models.ServiceFailed}, {1, 0, 4, models.ServiceNotEnabled}, {1, 0, 3, models.ServiceNotEnabled},
	} {
		if got := winState(tc.state, tc.exit, tc.start); got != tc.want {
			t.Errorf("winState(%d, %d, %d) = %q, want %q", tc.state, tc.exit, tc.start, got, tc.want)
		}
	}
}
