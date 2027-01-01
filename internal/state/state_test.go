package state

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rossijonas/stamp/internal/backup"
	"github.com/rossijonas/stamp/internal/repository"
)

type stubLister struct {
	name         string
	installed    []string
	repos        []repository.Info
	listErr      error
	listReposErr error
}

func (s *stubLister) Name() string {
	return s.name
}

func (s *stubLister) ListInstalled(context.Context) ([]string, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.installed, nil
}

func (s *stubLister) ListRepos(context.Context) ([]repository.Info, error) {
	if s.listReposErr != nil {
		return nil, s.listReposErr
	}
	return s.repos, nil
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "stamp-state-test-*")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(tempDir) }()

	snap := Snapshot{
		Manager:   "brew",
		Packages:  []string{"lazygit", "ripgrep", "jq"},
		UpdatedAt: time.Now().UTC().Truncate(time.Second), // Truncate to avoid millisecond serialisation differences
	}

	err = Save(tempDir, snap)
	require.NoError(t, err)

	loaded, err := Load(tempDir, "brew")
	require.NoError(t, err)

	assert.Equal(t, snap.Manager, loaded.Manager)
	assert.Equal(t, snap.Packages, loaded.Packages)
	assert.True(t, snap.UpdatedAt.Equal(loaded.UpdatedAt.UTC()))
}

func TestLoadNotFound(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "stamp-state-test-*")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(tempDir) }()

	_, err = Load(tempDir, "nonexistent")
	require.Error(t, err)
	assert.True(t, os.IsNotExist(errors.Unwrap(err)))
}

func TestDiff(t *testing.T) {
	tests := []struct {
		name        string
		oldPackages []string
		newPackages []string
		expected    *Delta
	}{
		{
			name:        "no changes",
			oldPackages: []string{"a", "b", "c"},
			newPackages: []string{"a", "b", "c"},
			expected: &Delta{
				Manager: "dnf",
				Added:   []string{},
				Removed: []string{},
			},
		},
		{
			name:        "only additions",
			oldPackages: []string{"a", "b"},
			newPackages: []string{"a", "b", "c", "d"},
			expected: &Delta{
				Manager: "dnf",
				Added:   []string{"c", "d"},
				Removed: []string{},
			},
		},
		{
			name:        "only removals",
			oldPackages: []string{"a", "b", "c"},
			newPackages: []string{"a"},
			expected: &Delta{
				Manager: "dnf",
				Added:   []string{},
				Removed: []string{"b", "c"},
			},
		},
		{
			name:        "additions and removals",
			oldPackages: []string{"a", "b", "c"},
			newPackages: []string{"b", "c", "d", "e"},
			expected: &Delta{
				Manager: "dnf",
				Added:   []string{"d", "e"},
				Removed: []string{"a"},
			},
		},
		{
			name:        "empty to full",
			oldPackages: []string{},
			newPackages: []string{"a", "b"},
			expected: &Delta{
				Manager: "dnf",
				Added:   []string{"a", "b"},
				Removed: []string{},
			},
		},
		{
			name:        "full to empty",
			oldPackages: []string{"a", "b"},
			newPackages: []string{},
			expected: &Delta{
				Manager: "dnf",
				Added:   []string{},
				Removed: []string{"a", "b"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldS := Snapshot{Manager: "dnf", Packages: tt.oldPackages}
			newS := Snapshot{Manager: "dnf", Packages: tt.newPackages}

			result := Diff(oldS, newS)
			assert.Equal(t, tt.expected.Manager, result.Manager)
			assert.ElementsMatch(t, tt.expected.Added, result.Added)
			assert.ElementsMatch(t, tt.expected.Removed, result.Removed)
			assert.Empty(t, result.AddedRepos)
			assert.Empty(t, result.RemovedRepos)
		})
	}
}

func TestDiff_ReposAdded(t *testing.T) {
	t.Parallel()
	oldS := Snapshot{
		Manager:      "brew",
		Packages:     []string{"git"},
		Repositories: []repository.Info{},
	}
	newS := Snapshot{
		Manager:  "brew",
		Packages: []string{"git"},
		Repositories: []repository.Info{
			{Name: "aovestdipaperino/tap"},
			{Name: "yvgude/lean-ctx"},
		},
	}

	result := Diff(oldS, newS)
	assert.Equal(t, "brew", result.Manager)
	assert.Empty(t, result.Added)
	assert.Empty(t, result.Removed)
	assert.Len(t, result.AddedRepos, 2)
	assert.Empty(t, result.RemovedRepos)
}

func TestDiff_ReposRemoved(t *testing.T) {
	t.Parallel()
	oldS := Snapshot{
		Manager:  "brew",
		Packages: []string{"git"},
		Repositories: []repository.Info{
			{Name: "old-tap"},
		},
	}
	newS := Snapshot{
		Manager:      "brew",
		Packages:     []string{"git"},
		Repositories: []repository.Info{},
	}

	result := Diff(oldS, newS)
	assert.Len(t, result.RemovedRepos, 1)
	assert.Empty(t, result.AddedRepos)
}

func TestDiff_ReposMixed(t *testing.T) {
	t.Parallel()
	oldS := Snapshot{
		Manager: "brew",
		Repositories: []repository.Info{
			{Name: "a"}, {Name: "b"},
		},
	}
	newS := Snapshot{
		Manager: "brew",
		Repositories: []repository.Info{
			{Name: "b"}, {Name: "c"},
		},
	}

	result := Diff(oldS, newS)
	assert.Len(t, result.AddedRepos, 1)
	assert.Equal(t, "c", result.AddedRepos[0].Name)
	assert.Len(t, result.RemovedRepos, 1)
	assert.Equal(t, "a", result.RemovedRepos[0].Name)
}

func TestDiffAll_Empty(t *testing.T) {
	deltas := DiffAll(nil, nil)
	assert.Empty(t, deltas)
}

func TestDiffAll(t *testing.T) {
	oldSnaps := []Snapshot{
		{
			Manager:  "brew",
			Packages: []string{"lazygit", "jq"},
			Repositories: []repository.Info{
				{Name: "homebrew/core"},
			},
		},
		{
			Manager:  "dnf",
			Packages: []string{"htop", "curl"},
		},
	}

	newSnaps := []Snapshot{
		{
			Manager:  "brew",
			Packages: []string{"lazygit", "ripgrep"},
			Repositories: []repository.Info{
				{Name: "homebrew/core"},
				{Name: "aovestdipaperino/tap"},
			},
		},
		{
			Manager:  "dnf",
			Packages: []string{"htop", "curl", "tmux"},
		},
		{
			Manager:  "flatpak",
			Packages: []string{"spotify"},
		},
	}

	deltas := DiffAll(oldSnaps, newSnaps)
	require.Len(t, deltas, 3)

	brewDelta := deltas[0]
	assert.Equal(t, "brew", brewDelta.Manager)
	assert.ElementsMatch(t, []string{"ripgrep"}, brewDelta.Added)
	assert.ElementsMatch(t, []string{"jq"}, brewDelta.Removed)
	assert.Len(t, brewDelta.AddedRepos, 1)
	assert.Equal(t, "aovestdipaperino/tap", brewDelta.AddedRepos[0].Name)
	assert.Empty(t, brewDelta.RemovedRepos)

	dnfDelta := deltas[1]
	assert.Equal(t, "dnf", dnfDelta.Manager)
	assert.ElementsMatch(t, []string{"tmux"}, dnfDelta.Added)
	assert.Empty(t, dnfDelta.Removed)
	assert.Empty(t, dnfDelta.AddedRepos)
	assert.Empty(t, dnfDelta.RemovedRepos)

	flatpakDelta := deltas[2]
	assert.Equal(t, "flatpak", flatpakDelta.Manager)
	assert.ElementsMatch(t, []string{"spotify"}, flatpakDelta.Added)
	assert.Empty(t, flatpakDelta.Removed)
	assert.Empty(t, flatpakDelta.AddedRepos)
	assert.Empty(t, flatpakDelta.RemovedRepos)
}

func TestCurrent_Success(t *testing.T) {
	ctx := context.Background()

	mockBrew := &stubLister{
		name:      "brew",
		installed: []string{"lazygit", "jq"},
	}

	mockDNF := &stubLister{
		name:      "dnf",
		installed: []string{"htop", "curl"},
	}

	listers := []Lister{mockBrew, mockDNF}

	snapshots, err := Current(ctx, listers)
	require.NoError(t, err)
	require.Len(t, snapshots, 2)

	snapMap := make(map[string]Snapshot)
	for _, s := range snapshots {
		snapMap[s.Manager] = s
	}

	brewSnap, ok := snapMap["brew"]
	require.True(t, ok)
	assert.ElementsMatch(t, []string{"lazygit", "jq"}, brewSnap.Packages)

	dnfSnap, ok := snapMap["dnf"]
	require.True(t, ok)
	assert.ElementsMatch(t, []string{"htop", "curl"}, dnfSnap.Packages)
}

func TestCurrent_Error(t *testing.T) {
	ctx := context.Background()

	mockBrew := &stubLister{
		name:      "brew",
		installed: []string{"lazygit"},
	}

	mockDNF := &stubLister{
		name:    "dnf",
		listErr: errors.New("dnf command failed"),
	}

	listers := []Lister{mockBrew, mockDNF}

	_, err := Current(ctx, listers)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dnf command failed")
}

func TestCurrentBestEffort_SkipsFailedManager(t *testing.T) {
	ctx := context.Background()
	brew := &stubLister{name: "brew", installed: []string{"lazygit"}}
	dnf := &stubLister{name: "dnf", listErr: errors.New("dnf broken")}

	snaps, warnings := CurrentBestEffort(ctx, []Lister{brew, dnf})
	require.Len(t, snaps, 1)
	assert.Equal(t, "brew", snaps[0].Manager)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "dnf")
	assert.Contains(t, warnings[0], "dnf broken")
}

func TestCurrentBestEffort_SortsWarnings(t *testing.T) {
	ctx := context.Background()
	dnf := &stubLister{name: "dnf", listErr: errors.New("dnf broken")}
	brew := &stubLister{name: "brew", listErr: errors.New("brew broken")}

	_, warnings := CurrentBestEffort(ctx, []Lister{dnf, brew})
	require.Len(t, warnings, 2)
	assert.Contains(t, warnings[0], "brew")
	assert.Contains(t, warnings[1], "dnf")
}

func TestSnapshotDir(t *testing.T) {
	// Custom XDG_DATA_HOME to isolate tests
	tempDir, err := os.MkdirTemp("", "stamp-xdg-test-*")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(tempDir) }()

	oldXdg := os.Getenv("XDG_DATA_HOME")
	err = os.Setenv("XDG_DATA_HOME", tempDir)
	require.NoError(t, err)
	defer func() { _ = os.Setenv("XDG_DATA_HOME", oldXdg) }()

	dir, err := SnapshotDir()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(tempDir, "stamp", "snapshots"), dir)

	// Confirm directory exists
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
}

func TestXdgStateDir_Fallback(t *testing.T) {
	oldXdg := os.Getenv("XDG_DATA_HOME")
	err := os.Setenv("XDG_DATA_HOME", "")
	require.NoError(t, err)
	defer func() { _ = os.Setenv("XDG_DATA_HOME", oldXdg) }()

	dir := xdgStateDir()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".local", "share", "stamp"), dir)
}

func TestSnapshotDir_Error(t *testing.T) {
	// Custom XDG_DATA_HOME pointing to a temp file, so os.MkdirAll fails
	tempFile, err := os.CreateTemp("", "stamp-xdg-error-*")
	require.NoError(t, err)
	defer func() { _ = os.Remove(tempFile.Name()) }()

	oldXdg := os.Getenv("XDG_DATA_HOME")
	err = os.Setenv("XDG_DATA_HOME", tempFile.Name())
	require.NoError(t, err)
	defer func() { _ = os.Setenv("XDG_DATA_HOME", oldXdg) }()

	_, err = SnapshotDir()
	require.Error(t, err)
}

func TestSnapshotDirPath_NoCreate(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", tmpDir)
	p := SnapshotDirPath()
	assert.Equal(t, filepath.Join(tmpDir, "stamp", "snapshots"), p)
	_, err := os.Stat(p)
	assert.True(t, os.IsNotExist(err), "SnapshotDirPath should not create the directory")
}

func TestBackupSnapshots(t *testing.T) {
	tmpDir := t.TempDir()
	snapDir := filepath.Join(tmpDir, "snapshots")
	require.NoError(t, os.MkdirAll(snapDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(snapDir, "brew.json"), []byte("{}"), 0600))

	backupPath, err := BackupSnapshots(snapDir)
	require.NoError(t, err)
	assert.Contains(t, backupPath, snapDir)
	assert.Contains(t, backupPath, ".bak")

	_, err = os.Stat(snapDir)
	assert.True(t, os.IsNotExist(err), "original snapshots dir should be renamed")

	entries, err := os.ReadDir(backupPath)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
	assert.Equal(t, "brew.json", entries[0].Name())
}

func TestBackupSnapshots_NoDir(t *testing.T) {
	_, err := BackupSnapshots("/nonexistent/snapshots")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to backup snapshots")
}

// TestBackupSnapshots_SameSecondCollision guards against a same-second re-init
// (e.g. `stamp init` run twice in quick succession): the second backup must get
// a suffixed path instead of colliding on the directory rename (ENOTEMPTY).
func TestBackupSnapshots_SameSecondCollision(t *testing.T) {
	tmpDir := t.TempDir()
	snapDir := filepath.Join(tmpDir, "snapshots")
	require.NoError(t, os.MkdirAll(snapDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(snapDir, "brew.json"), []byte("{}"), 0600))

	first, err := BackupSnapshots(snapDir)
	require.NoError(t, err)

	// Re-create the snapshots dir, then back it up again immediately — the
	// timestamp may be identical to the first backup.
	require.NoError(t, os.MkdirAll(snapDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(snapDir, "brew.json"), []byte("{}"), 0600))

	second, err := BackupSnapshots(snapDir)
	require.NoError(t, err)
	assert.NotEqual(t, first, second, "backups must not collide")
}

func TestSave_AtomicReplace(t *testing.T) {
	dir := t.TempDir()
	oldSnap := Snapshot{
		Manager:   "brew",
		Packages:  []string{"old"},
		UpdatedAt: time.Unix(1, 0).UTC(),
	}
	require.NoError(t, Save(dir, oldSnap))

	path := filepath.Join(dir, "brew.json")
	//nolint:gosec // path is a controlled temp file
	oldFile, err := os.Open(path)
	require.NoError(t, err)
	defer func() { _ = oldFile.Close() }()

	oldBefore, err := io.ReadAll(oldFile)
	require.NoError(t, err)

	newSnap := Snapshot{
		Manager:   "brew",
		Packages:  []string{"new"},
		UpdatedAt: time.Unix(2, 0).UTC(),
	}
	require.NoError(t, Save(dir, newSnap))

	loaded, err := Load(dir, "brew")
	require.NoError(t, err)
	assert.Equal(t, []string{"new"}, loaded.Packages)

	_, err = oldFile.Seek(0, io.SeekStart)
	require.NoError(t, err)
	oldAfter, err := io.ReadAll(oldFile)
	require.NoError(t, err)
	assert.Equal(t, oldBefore, oldAfter, "saving must replace via rename, not rewrite old inode in place")

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), info.Mode().Perm())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "brew.json", entries[0].Name())
}

func TestSave_RenameFailure_CleansTemp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "brew.json")
	require.NoError(t, os.Mkdir(target, 0700))
	keepPath := filepath.Join(target, "keep")
	require.NoError(t, os.WriteFile(keepPath, []byte("keep"), 0600))

	err := Save(dir, Snapshot{Manager: "brew", Packages: []string{"old"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to rename temp snapshot")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "brew.json", entries[0].Name())

	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.True(t, info.IsDir())

	//nolint:gosec // path is a controlled temp file
	data, err := os.ReadFile(keepPath)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(data))
}

func TestSave_CreateTempError(t *testing.T) {
	// Attempt to save to an invalid directory (should fail on os.CreateTemp)
	snap := Snapshot{
		Manager:  "brew",
		Packages: []string{"lazygit"},
	}
	err := Save("/nonexistent-directory/snapshots", snap)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to create temp snapshot")
}

func TestRotateSnapshotBackups(t *testing.T) {
	tmpDir := t.TempDir()
	base := filepath.Join(tmpDir, "snapshots")
	for _, age := range []int{1, 2, 3, 4} {
		ts := time.Now().UTC().Add(-time.Duration(age) * 24 * time.Hour).Format("20060102T150405Z")
		dir := fmt.Sprintf("%s.%s.bak", base, ts)
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "sub"), 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "brew.json"), []byte("{}"), 0600))
	}

	n, err := RotateSnapshotBackups(base, backup.Policy{MaxKeep: 2})
	require.NoError(t, err)
	assert.Equal(t, 2, n)
}

func TestRotateSnapshotBackups_NoBackups(t *testing.T) {
	tmpDir := t.TempDir()
	base := filepath.Join(tmpDir, "snapshots")
	n, err := RotateSnapshotBackups(base, backup.Policy{MaxKeep: 2})
	require.NoError(t, err)
	assert.Zero(t, n)
}

func TestRotateSnapshotBackups_InvalidGlob(t *testing.T) {
	_, err := RotateSnapshotBackups("[", backup.Policy{MaxKeep: 1})
	require.Error(t, err)
}

func TestDiff_SingleElementChanges(t *testing.T) {
	oldS := Snapshot{Manager: "dnf", Packages: []string{"a"}}
	newS := Snapshot{Manager: "dnf", Packages: []string{"b"}}
	result := Diff(oldS, newS)
	assert.ElementsMatch(t, []string{"b"}, result.Added)
	assert.ElementsMatch(t, []string{"a"}, result.Removed)
}

func TestSave_InvalidManagerName(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "stamp-state-test-*")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(tempDir) }()

	snap := Snapshot{
		Manager:  "../evil",
		Packages: []string{},
	}
	err = Save(tempDir, snap)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid manager name")
}

func TestLoad_InvalidManagerName(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "stamp-state-test-*")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(tempDir) }()

	_, err = Load(tempDir, "../evil")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid manager name")
}

func TestUnmarshalJSON_OldFormat(t *testing.T) {
	// Old format: Repositories was a []string, not []RepositoryInfo
	oldJSON := `{"manager":"brew","packages":["htop"],"repositories":["homebrew/core","homebrew/cask"]}`
	var s Snapshot
	err := s.UnmarshalJSON([]byte(oldJSON))
	require.NoError(t, err)
	assert.Equal(t, "brew", s.Manager)
	assert.Equal(t, []string{"htop"}, s.Packages)
	require.Len(t, s.Repositories, 2)
	assert.Equal(t, "homebrew/core", s.Repositories[0].Name)
	assert.Equal(t, "homebrew/cask", s.Repositories[1].Name)
}

func TestUnmarshalJSON_Invalid(t *testing.T) {
	invalidJSON := `{"manager":"brew","repositories":12345}`
	var s Snapshot
	err := s.UnmarshalJSON([]byte(invalidJSON))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to unmarshal repositories")
}

func TestXDGStateDir_FallbackNoHome(t *testing.T) {
	oldHome := os.Getenv("HOME")
	require.NoError(t, os.Setenv("HOME", ""))
	defer func() { _ = os.Setenv("HOME", oldHome) }()

	oldXdg := os.Getenv("XDG_DATA_HOME")
	require.NoError(t, os.Setenv("XDG_DATA_HOME", ""))
	defer func() { _ = os.Setenv("XDG_DATA_HOME", oldXdg) }()

	dir := xdgStateDir()
	// When HOME is empty and XDG_DATA_HOME is empty, uses "/tmp" as fallback
	assert.Contains(t, dir, "stamp")
}

func TestDiffSorted(t *testing.T) {
	// diffSorted with one side empty
	added, removed := diffSorted([]string{}, []string{"a", "b"})
	assert.ElementsMatch(t, []string{"a", "b"}, added)
	assert.Empty(t, removed)

	added, removed = diffSorted([]string{"a", "b"}, []string{})
	assert.Empty(t, added)
	assert.ElementsMatch(t, []string{"a", "b"}, removed)
}

func TestCurrent_ListReposError_NonFatal(t *testing.T) {
	ctx := context.Background()
	mock := &stubLister{
		name:         "dnf",
		installed:    []string{"htop", "curl"},
		listReposErr: errors.New("list repos failed"),
	}
	snaps, err := Current(ctx, []Lister{mock})
	require.NoError(t, err)
	require.Len(t, snaps, 1)
	assert.ElementsMatch(t, []string{"htop", "curl"}, snaps[0].Packages)
	assert.Empty(t, snaps[0].Repositories)
	require.Len(t, snaps[0].Warnings, 1)
	assert.Contains(t, snaps[0].Warnings[0], "failed to list repositories")
	assert.Contains(t, snaps[0].Warnings[0], "list repos failed")
}

func TestCurrent_AllFail(t *testing.T) {
	ctx := context.Background()
	mock := &stubLister{
		name:         "dnf",
		listErr:      errors.New("fail"),
		listReposErr: errors.New("fail"),
	}
	_, err := Current(ctx, []Lister{mock})
	require.Error(t, err)
}

func TestLoad_UnmarshalError(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "stamp-state-test-*")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(tempDir) }()

	// Write invalid JSON file
	path := filepath.Join(tempDir, "brew.json")
	//nolint:gosec // permissions are restricted to 0600
	err = os.WriteFile(path, []byte("{invalid-json}"), 0600)
	require.NoError(t, err)

	_, err = Load(tempDir, "brew")
	require.Error(t, err)
}
