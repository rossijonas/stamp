---
---

## stamp reconcile

Detect packages installed outside stamp and add them to the manifest

### Synopsis

Compare the current system package state against the last snapshot.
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
a clean state.

```
stamp reconcile [flags]
```

### Examples

```
  # track packages installed outside stamp
  # unlistable managers are skipped with a warning
  stamp reconcile

  # preview drift without tracking
  stamp reconcile --dry-run

  # reconcile a single package manager
  stamp reconcile -m dnf

  # missing manifest packages are reported as a warning
```

### Options

```
  -d, --dry-run          preview drift without tracking
  -h, --help             help for reconcile
  -m, --manager string   package manager to reconcile
```

### Options inherited from parent commands

```
  -j, --json      output results in JSON format
  -v, --verbose   enable debug logging
  -y, --yes       auto-accept all prompts
```

### SEE ALSO

* [stamp](stamp.html)	 - A lightweight yet powerful tool that wraps many package managers into one

