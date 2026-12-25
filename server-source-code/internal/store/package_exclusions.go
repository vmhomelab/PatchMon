package store

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
)

// A package name in which * stands for any characters. The agent accepts the same.
var packagePatternRe = regexp.MustCompile(`^[a-zA-Z0-9*][a-zA-Z0-9._+*-]*$`)

// ValidPackagePattern reports whether p names packages. A pattern of nothing but * is refused,
// because it would stop all updates.
func ValidPackagePattern(p string) bool {
	return len(p) <= 256 && packagePatternRe.MatchString(p) && strings.Trim(p, "*") != ""
}

// PackageExcluded reports whether a pattern matches the package name.
func PackageExcluded(patterns []string, name string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool {
		ok, err := path.Match(p, name)
		return err == nil && ok
	})
}

// ErrOnlyExcludedPackages means that every package of a run is excluded from updates.
var ErrOnlyExcludedPackages = errors.New("every selected package is excluded from updates")

// ExcludedPackages returns the patterns of the packages that must not be updated on a host.
func (s *PatchRunsStore) ExcludedPackages(ctx context.Context, hostID string) ([]string, error) {
	return s.db.DB(ctx).Queries.ListExcludedPackagesForHost(ctx, hostID)
}

// SetExcludedPackages records what a run was told to leave out.
func (s *PatchRunsStore) SetExcludedPackages(ctx context.Context, runID string, patterns []string) error {
	return s.db.DB(ctx).Queries.SetPatchRunExcludedPackages(ctx, db.SetPatchRunExcludedPackagesParams{ID: runID, ExcludedPackages: patterns})
}

// WithoutExcluded drops the excluded packages from a selection.
func WithoutExcluded(patterns, names []string) ([]string, error) {
	kept := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return PackageExcluded(patterns, n) })
	if len(kept) == 0 && len(names) > 0 {
		return nil, ErrOnlyExcludedPackages
	}
	return kept, nil
}
