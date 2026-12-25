package packages

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"patchmon-agent/internal/winsec"
)

var kbNumberPattern = regexp.MustCompile(`^\d{6,8}$`)

// KBNumber returns the digits of a KB identifier such as "KB5005565" or "5005565".
func KBNumber(kb string) (string, bool) {
	n := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(kb)), "KB")
	return n, kbNumberPattern.MatchString(n)
}

// blockedUpdatesPath holds the KB numbers Patchhaven must not let Windows install again. They
// are kept on disk because an update can only be hidden once Windows offers it again, which
// is usually after the restart that completes its removal.
func blockedUpdatesPath() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "PatchMon", "blocked_updates.json")
}

// readBlockedUpdates returns only well-formed KB numbers, since they are put into a script.
func readBlockedUpdates(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var kbs []string
	if json.Unmarshal(data, &kbs) != nil {
		return nil
	}
	return slices.DeleteFunc(kbs, func(kb string) bool { return !kbNumberPattern.MatchString(kb) })
}

func setUpdateBlocked(path, kb string, blocked bool) error {
	kbs := slices.DeleteFunc(readBlockedUpdates(path), func(k string) bool { return k == kb })
	if blocked {
		kbs = append(kbs, kb)
	}
	if len(kbs) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(kbs)
	if err != nil {
		return err
	}
	if err := winsec.EnsureDataDir(); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func blockedKBsAssignment(kbs []string) string {
	quoted := make([]string, len(kbs))
	for i, kb := range kbs {
		quoted[i] = "'" + kb + "'"
	}
	return "$blockedKBs = @(" + strings.Join(quoted, ", ") + ")\n"
}
