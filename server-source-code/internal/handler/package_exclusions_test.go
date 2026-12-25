package handler

import (
	"io"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
)

func TestPackageExclusions(t *testing.T) {
	f := newPatchScriptFixture(t)
	h := NewPackageExclusionsHandler(f.d, store.NewAuditLogsStore(f.d), slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.router.Get("/exclusions", h.List)
	f.router.Post("/exclusions", h.Create)
	f.router.Put("/exclusions/{id}", h.Update)
	f.router.Delete("/exclusions/{id}", h.Delete)
	rule := func(change map[string]any) map[string]any {
		body := map[string]any{"name": "Databases", "patterns": []string{" postgresql* ", "docker-ce", "docker-ce"}, "host_group_ids": []string{"g"}}
		maps.Copy(body, change)
		return body
	}
	for name, change := range map[string]map[string]any{
		"no name":     {"name": " "},
		"no packages": {"patterns": []string{}},
		"everything":  {"patterns": []string{"**"}},
		"an option":   {"patterns": []string{"--root=/"}},
		"a class":     {"patterns": []string{"a[bc]"}},
		"a newline":   {"patterns": []string{"a\nPin: x"}},
		"too long":    {"patterns": []string{strings.Repeat("a", 257)}},
		"no hosts":    {"host_group_ids": []string{}},
	} {
		if code, _ := f.do("POST", "/exclusions", "patcher", rule(change)); code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, code)
		}
	}

	code, created := f.do("POST", "/exclusions", "patcher", rule(nil))
	if code != http.StatusCreated || !reflect.DeepEqual(created["patterns"], []any{"docker-ce", "postgresql*"}) {
		t.Fatalf("create = %d %v", code, created)
	}
	path := "/exclusions/" + created["id"].(string)
	code, updated := f.do("PUT", path, "patcher", rule(map[string]any{"all_hosts": true}))
	if code != http.StatusOK || updated["all_hosts"] != true || len(updated["host_group_ids"].([]any)) != 0 {
		t.Errorf("update = %d %v", code, updated)
	}
	if _, out := f.do("GET", "/exclusions", "patcher", nil); len(out["exclusions"].([]any)) != 1 {
		t.Errorf("list = %v", out)
	}
	if code, _ := f.do("DELETE", path, "patcher", nil); code != http.StatusNoContent {
		t.Errorf("delete = %d", code)
	}
	if code, _ := f.do("DELETE", path, "patcher", nil); code != http.StatusNotFound {
		t.Errorf("second delete = %d", code)
	}
}
