// Package state handles the point-in-time snapshotting of package states
// and calculating the delta (drift) between snapshots.
package state

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rossijonas/stamp/internal/backup"
	"github.com/rossijonas/stamp/internal/repository"
)

// Snapshot represents a point-in-time record of packages and repositories installed
// by a single package manager.
type Snapshot struct {
	Manager      string            `json:"manager"`
	Packages     []string          `json:"packages"`
	Repositories []repository.Info `json:"repositories,omitempty"`
	Warnings     []string          `json:"-"` // non-fatal errors from live adapter calls
	UpdatedAt    time.Time         `json:"updated_at"`
}

// UnmarshalJSON implements json.Unmarshaler for backward compatibility with old
// snapshot format where Repositories was a []string.
func (s *Snapshot) UnmarshalJSON(data []byte) error {
	type snapshotAlias Snapshot
	alias := struct {
		Repositories json.RawMessage `json:"repositories,omitempty"`
		*snapshotAlias
	}{snapshotAlias: (*snapshotAlias)(s)}

	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}

	if len(alias.Repositories) == 0 {
		s.Repositories = nil
		return nil
	}

	// Try new format first ([]RepositoryInfo)
	var repos []repository.Info
	if err := json.Unmarshal(alias.Repositories, &repos); err == nil {
		s.Repositories = repos
		return nil
	}

	// Fallback to old format ([]string)
	var names []string
	if err := json.Unmarshal(alias.Repositories, &names); err != nil {
		return fmt.Errorf("failed to unmarshal repositories")
	}
	s.Repositories = make([]repository.Info, len(names))
	for i, n := range names {
		s.Repositories[i] = repository.Info{Name: n}
	}
	return nil
}

// Delta represents the difference (added and removed packages/repos) between two snapshots.
type Delta struct {
	Manager      string            `json:"manager"`
	Added        []string          `json:"added"`
	Removed      []string          `json:"removed"`
	AddedRepos   []repository.Info `json:"added_repos,omitempty"`
	RemovedRepos []repository.Info `json:"removed_repos,omitempty"`
}

// Lister provides the state collection operations needed for snapshots.
type Lister interface {
	Name() string
	ListInstalled(context.Context) ([]string, error)
	ListRepos(context.Context) ([]repository.Info, error)
}

func xdgStateDir() string {
	d := os.Getenv("XDG_DATA_HOME")
	if d == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "/tmp"
		}
		d = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(d, "stamp")
}

// SnapshotDirPath returns the path to the snapshots directory without creating it.
func SnapshotDirPath() string {
	return filepath.Join(xdgStateDir(), "snapshots")
}

// SnapshotDir returns the path to the snapshots directory and creates it if it doesn't exist.
func SnapshotDir() (string, error) {
	dir := SnapshotDirPath()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("failed to create snapshot directory: %w", err)
	}
	return dir, nil
}

// uniqueBackupPath returns <path>.<ts>.bak, appending a numeric suffix if the
// target already exists. Without this, two backups created within the same
// second (e.g. rapid re-init) would collide — for a directory target the
// second rename would fail with ENOTEMPTY.
func uniqueBackupPath(path, ts string) string {
	candidate := path + "." + ts + ".bak"
	for i := 2; pathExists(candidate); i++ {
		candidate = fmt.Sprintf("%s.%s.%d.bak", path, ts, i)
	}
	return candidate
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// BackupSnapshots renames the snapshots directory to a timestamped backup.
// Format: <path>.<YYYYMMDD>THHMMSSZ.bak
func BackupSnapshots(snapDir string) (string, error) {
	ts := time.Now().UTC().Format("20060102T150405Z")
	backupDir := uniqueBackupPath(snapDir, ts)
	if err := os.Rename(snapDir, backupDir); err != nil {
		return "", fmt.Errorf("failed to backup snapshots to %s: %w", backupDir, err)
	}
	return backupDir, nil
}

// RotateSnapshotBackups prunes snapshot backup directories
// (<snapDir>.<TS>.bak/) per the given retention policy. Returns the number of
// backup directories removed.
func RotateSnapshotBackups(snapDir string, p backup.Policy) (int, error) {
	return backup.Rotate(snapDir+".*.bak", p)
}

// Save writes a snapshot as a JSON file to disk using a same-directory temp
// file and atomic rename.
func Save(dir string, snap Snapshot) error {
	if filepath.Base(snap.Manager) != snap.Manager {
		return fmt.Errorf("invalid manager name: %s", snap.Manager)
	}
	path := filepath.Join(dir, fmt.Sprintf("%s.json", snap.Manager))
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal snapshot for %s: %w", snap.Manager, err)
	}

	tmpFile, err := os.CreateTemp(dir, fmt.Sprintf(".%s.json.*.tmp", snap.Manager))
	if err != nil {
		return fmt.Errorf("failed to create temp snapshot for %s: %w", snap.Manager, err)
	}
	tmpName := tmpFile.Name()

	var success bool
	defer func() {
		_ = tmpFile.Close()
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		return fmt.Errorf("failed to write snapshot for %s: %w", snap.Manager, err)
	}

	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("failed to close temp snapshot for %s: %w", snap.Manager, err)
	}

	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("failed to rename temp snapshot %s to %s: %w", tmpName, path, err)
	}

	success = true
	return nil
}

// Load reads a snapshot from disk for the given package manager.
func Load(dir, managerName string) (*Snapshot, error) {
	if filepath.Base(managerName) != managerName {
		return nil, fmt.Errorf("invalid manager name: %s", managerName)
	}
	path := filepath.Join(dir, fmt.Sprintf("%s.json", managerName))
	//nolint:gosec // path is constructed safely inside state package
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read snapshot for %s: %w", managerName, err)
	}

	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("failed to unmarshal snapshot for %s: %w", managerName, err)
	}

	return &snap, nil
}

// Current fetches the live list of installed packages and repositories from all
// listers concurrently. A ListInstalled failure aborts the snapshot.
func Current(ctx context.Context, listers []Lister) ([]Snapshot, error) {
	results := collectSnapshots(ctx, listers)
	snapshots := make([]Snapshot, 0, len(listers))
	for _, r := range results {
		if r.err != nil {
			return nil, r.err
		}
		snapshots = append(snapshots, r.snap)
	}
	return snapshots, nil
}

// CurrentBestEffort is Current with per-manager degradation: a manager whose
// ListInstalled fails is skipped and reported as a warning. Skipping (rather
// than recording an empty snapshot) avoids false "removed" drift for that
// manager. Callers must treat an empty snapshot list with warnings as a total
// failure.
func CurrentBestEffort(ctx context.Context, listers []Lister) ([]Snapshot, []string) {
	results := collectSnapshots(ctx, listers)
	snapshots := make([]Snapshot, 0, len(listers))
	var warnings []string
	for _, r := range results {
		if r.err != nil {
			warnings = append(warnings, r.err.Error())
			continue
		}
		snapshots = append(snapshots, r.snap)
	}
	sort.Strings(warnings)
	return snapshots, warnings
}

type snapshotResult struct {
	snap Snapshot
	err  error
}

func collectSnapshots(ctx context.Context, listers []Lister) []snapshotResult {
	ch := make(chan snapshotResult, len(listers))
	var wg sync.WaitGroup

	for _, lister := range listers {
		wg.Add(1)
		go func(l Lister) {
			defer wg.Done()
			packages, err := l.ListInstalled(ctx)
			if err != nil {
				ch <- snapshotResult{err: fmt.Errorf("failed to list installed for %s: %w", l.Name(), err)}
				return
			}
			var repoWarnings []string
			repos, err := l.ListRepos(ctx)
			if err != nil {
				// Non-fatal: repo listing may be unsupported or transient.
				// Use empty list — reconcile sees no repo drift for this adapter.
				repoWarnings = append(repoWarnings, fmt.Sprintf("failed to list repositories: %v", err))
				repos = nil
			}
			ch <- snapshotResult{
				snap: Snapshot{
					Manager:      l.Name(),
					Packages:     packages,
					Repositories: repos,
					Warnings:     repoWarnings,
					UpdatedAt:    time.Now(),
				},
			}
		}(lister)
	}

	wg.Wait()
	close(ch)

	results := make([]snapshotResult, 0, len(listers))
	for r := range ch {
		results = append(results, r)
	}
	return results
}

// diffSorted computes added/removed between two sorted slices.
func diffSorted(a, b []string) (added, removed []string) {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		o, n := a[i], b[j]
		switch {
		case o < n:
			removed = append(removed, o)
			i++
		case o > n:
			added = append(added, n)
			j++
		default:
			i++
			j++
		}
	}
	for ; i < len(a); i++ {
		removed = append(removed, a[i])
	}
	for ; j < len(b); j++ {
		added = append(added, b[j])
	}
	return added, removed
}

// diffSortedRepos computes added/removed repositories between two sorted slices,
// comparing by Name only (URL changes are not drift).
func diffSortedRepos(a, b []repository.Info) (added, removed []repository.Info) {
	slices.SortFunc(a, func(x, y repository.Info) int {
		return strings.Compare(x.Name, y.Name)
	})
	slices.SortFunc(b, func(x, y repository.Info) int {
		return strings.Compare(x.Name, y.Name)
	})

	i, j := 0, 0
	for i < len(a) && j < len(b) {
		o, n := a[i], b[j]
		switch {
		case o.Name < n.Name:
			removed = append(removed, o)
			i++
		case o.Name > n.Name:
			added = append(added, n)
			j++
		default:
			i++
			j++
		}
	}
	for ; i < len(a); i++ {
		removed = append(removed, a[i])
	}
	for ; j < len(b); j++ {
		added = append(added, b[j])
	}
	return added, removed
}

// Diff calculates the added and removed packages and repositories between an old and new snapshot.
func Diff(oldSnap, newSnap Snapshot) *Delta {
	oldPkgs := slices.Clone(oldSnap.Packages)
	newPkgs := slices.Clone(newSnap.Packages)
	slices.Sort(oldPkgs)
	slices.Sort(newPkgs)

	added, removed := diffSorted(oldPkgs, newPkgs)

	addedRepos, removedRepos := diffSortedRepos(oldSnap.Repositories, newSnap.Repositories)

	return &Delta{
		Manager:      newSnap.Manager,
		Added:        added,
		Removed:      removed,
		AddedRepos:   addedRepos,
		RemovedRepos: removedRepos,
	}
}

// DiffAll calculates the diffs across all snapshots.
// Returns a slice of Deltas mapped by manager.
func DiffAll(oldSnaps, newSnaps []Snapshot) []Delta {
	oldMap := make(map[string]Snapshot)
	for _, s := range oldSnaps {
		oldMap[s.Manager] = s
	}

	deltas := make([]Delta, 0, len(newSnaps))
	for _, n := range newSnaps {
		o, ok := oldMap[n.Manager]
		if !ok {
			// If no old snapshot exists for this manager, treat all as added
			o = Snapshot{Manager: n.Manager, Packages: []string{}, Repositories: []repository.Info{}}
		}
		deltas = append(deltas, *Diff(o, n))
	}

	return deltas
}
