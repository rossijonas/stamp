package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rossijonas/stamp/internal/manager"
	"github.com/rossijonas/stamp/internal/manifest"
	"github.com/rossijonas/stamp/internal/state"
)

// runReconcileReport compares old and current snapshots, reports drift, and
// either tracks it (dryRun=false) or previews it (dryRun=true).
func runReconcileReport(cmd *cobra.Command, app *AppContext, snapDir string, oldSnaps, currentSnaps []state.Snapshot, dryRun bool) error {
	deltas := state.DiffAll(oldSnaps, currentSnaps)
	discovered, discoveredRepos := collectDiscovered(deltas)
	// Reconcile is a fallback for packages installed outside stamp:
	// drift already tracked in the manifest is not new drift.
	discovered, discoveredRepos = filterDiscoveredByManifest(discovered, discoveredRepos, app.manifest)
	missing := missingFromDeltas(deltas, app.manifest)
	errOut := cmd.ErrOrStderr()

	if len(discovered) == 0 && len(discoveredRepos) == 0 {
		// Nothing new to track. Missing manifest packages still get a
		// warning, but the new snapshot is recorded either way — it
		// reflects reality, and the manifest remains the intent.
		if len(missing) > 0 {
			renderMissing(errOut, missing)
		} else {
			renderNoDrift(errOut)
		}
		if !dryRun {
			saveCurrentSnaps(errOut, snapDir, currentSnaps)
		}
		return nil
	}

	renderDiscovered(errOut, discovered, discoveredRepos)
	if len(missing) > 0 {
		renderMissing(errOut, missing)
	}

	if dryRun {
		renderDryRunHint(errOut)
		return nil
	}

	// Back up the current manifest before mutating it. Copy-based so the
	// original stays in place — reconcile can run on a no-save path.
	if _, err := manifest.CopyBackup(app.manifestPath); err != nil {
		_, _ = fmt.Fprintf(errOut, "warning: failed to back up manifest: %v\n", err)
	}

	saveCurrentSnaps(errOut, snapDir, currentSnaps)

	trackedCount, trackedReposCount, err := saveAndTrack(discovered, discoveredRepos, app)
	if err != nil {
		return err
	}

	if n, err := manifest.RotateBackups(app.manifestPath, app.config.Backup.ManifestPolicy()); err != nil {
		_, _ = fmt.Fprintf(errOut, "warning: failed to rotate manifest backups: %v\n", err)
	} else if n > 0 {
		_, _ = fmt.Fprintf(errOut, "rotated %d manifest backup(s)\n", n)
	}

	renderTrackedSummary(errOut, trackedCount, trackedReposCount)
	return nil
}

// prepareReconcile loads the snapshot directory and old/current snapshots.
func prepareReconcile(cmd *cobra.Command, adapters []manager.Adapter) (snapDir string, oldSnaps, currentSnaps []state.Snapshot, warnings []string, err error) {
	// Always frame reconcile as a fallback and surface reliability
	// caveats before any drift is reported.
	renderReconcileBanner(cmd.ErrOrStderr())
	renderReliabilityNotes(cmd.ErrOrStderr(), adapters)

	snapDir, err = state.SnapshotDir()
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("failed to access snapshot directory: %w", err)
	}

	oldSnaps, err = loadOldSnapshots(adapters, snapDir)
	if err != nil {
		return "", nil, nil, nil, err
	}

	currentSnaps, warnings = state.CurrentBestEffort(cmd.Context(), snapshotListers(adapters))
	if len(currentSnaps) == 0 && len(warnings) > 0 {
		return "", nil, nil, nil, fmt.Errorf("failed to fetch current package state: %s", strings.Join(warnings, "; "))
	}
	printManagerWarnings(cmd.ErrOrStderr(), warnings)
	printSnapshotWarnings(cmd.ErrOrStderr(), currentSnaps)
	return snapDir, oldSnaps, currentSnaps, warnings, nil
}

// handleInitialBaseline saves the first snapshot or explains why it cannot.
func handleInitialBaseline(cmd *cobra.Command, snapDir string, currentSnaps []state.Snapshot, warnings []string, dryRun bool) {
	if len(warnings) > 0 {
		renderIncompleteBaseline(cmd.ErrOrStderr(), len(warnings))
		return
	}
	if dryRun {
		renderNoBaselineDryRun(cmd.ErrOrStderr())
		return
	}
	saveCurrentSnaps(cmd.ErrOrStderr(), snapDir, currentSnaps)
	renderBaselineTaken(cmd.ErrOrStderr())
}

func newReconcileCmd() *cobra.Command {
	var (
		managerFlag string
		dryRun      bool
	)

	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Detect packages installed outside stamp and add them to the manifest",
		Example: `  # track packages installed outside stamp
  # unlistable managers are skipped with a warning
  stamp reconcile

  # preview drift without tracking
  stamp reconcile --dry-run

  # reconcile a single package manager
  stamp reconcile -m dnf

  # missing manifest packages are reported as a warning`,
		Long: `Compare the current system package state against the last snapshot.
Any new packages found are auto-tracked to the manifest.
Use --dry-run to preview drift without tracking.

Before tracking, the current manifest is timestamp-backed up, and old
manifest backups are pruned per the [backup] policy in config.toml.
Dry-run performs no writes, no backups, and no rotation.
If a manager cannot list its installed packages, reconcile warns and skips
drift detection for that manager; other managers still reconcile.
On a first run, if any selected manager cannot list packages, reconcile does
not save a baseline; rerun when every manager can list packages.
If every selected manager fails, reconcile exits non-zero instead of reporting
a clean state.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			app := appFromCtx(cmd)
			if app.manifestErr != nil {
				return app.manifestErr
			}

			adapters, err := filterAdapters(app.adapters, managerFlag)
			if err != nil {
				return err
			}
			if len(adapters) == 0 {
				return catErr(ErrUnavailable, "no package managers available")
			}

			snapDir, oldSnaps, currentSnaps, warnings, err := prepareReconcile(cmd, adapters)
			if err != nil {
				return err
			}

			if len(oldSnaps) == 0 {
				handleInitialBaseline(cmd, snapDir, currentSnaps, warnings, dryRun)
				return nil
			}

			return runReconcileReport(cmd, app, snapDir, oldSnaps, currentSnaps, dryRun)
		},
	}

	cmd.Flags().StringVarP(&managerFlag, "manager", "m", "", "package manager to reconcile")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "d", false, "preview drift without tracking")
	return cmd
}
