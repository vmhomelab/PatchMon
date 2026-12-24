//go:build !windows

package packages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRunShellScript(t *testing.T) {
	for _, tc := range []struct {
		name, script, want string
		code               int64
	}{
		{"output of both streams", "echo out\necho err >&2\n", "out\nerr\n", 0},
		{"exit code", "echo no\nexit 7", "no\n", 7},
		{"environment", `echo "$PATCHMON_PATCH_RESULT"`, "completed\n", 0},
		{"own interpreter", "#!/usr/bin/env bash\na=(1 2 3)\necho ${#a[@]}\n", "3\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			var out strings.Builder
			code, err := RunShellScript(context.Background(), tc.script, []string{"PATCHMON_PATCH_RESULT=completed"}, func(s string) { out.WriteString(s) })
			if err != nil || code != tc.code || out.String() != tc.want {
				t.Fatalf("code %d, err %v, output %q", code, err, out.String())
			}
			if left, _ := os.ReadDir(tmp); len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
	if _, err := RunShellScript(context.Background(), "#!/no/such/shell\n", nil, func(string) {}); err == nil {
		t.Error("a missing interpreter is not an error")
	}
}

func TestRunShellScriptStopsEverythingItStarted(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	ctx, cancel := context.WithCancel(context.Background())
	started := time.Now()
	_, err := RunShellScript(ctx, "(sleep 2; touch "+marker+") &\necho started\nwait\n", nil, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	time.Sleep(2500*time.Millisecond - time.Since(started))
	if _, err := os.Stat(marker); err == nil {
		t.Error("a child process outlived the stopped script")
	}
}

func TestScriptInterpreter(t *testing.T) {
	for script, want := range map[string][]string{
		"echo hi":                      {"/bin/sh"},
		"#!\necho":                     {"/bin/sh"},
		"#!/bin/bash\n":                {"/bin/bash"},
		"#! /usr/bin/env python3 -u\n": {"/usr/bin/env", "python3 -u"},
	} {
		if got := scriptInterpreter(script); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", script, got, want)
		}
	}
}
