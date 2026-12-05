---
---

## Tracking External Installations

If you install a package directly with your native package manager (bypassing Stamp), `stamp reconcile` detects it and adds it to your manifest.

```bash
sudo dnf install ripgrep        # bypasses stamp
stamp reconcile                 # detects ripgrep and tracks it
```

```text
Discovered 1 new package(s):
  - ripgrep (dnf)
Discovered 1 new repository(ies):
  - codehaus-casa (copr)
Tracked 1 package(s), 1 repository(ies)
```

### Dry run

Preview what reconcile would track without committing:

```bash
stamp reconcile --dry-run
```

### Unavailable managers

If a manager cannot list its installed packages, reconcile warns and skips drift
detection for that manager; the other managers still reconcile and the command
exits 0. Nothing is treated as removed, and the previous snapshot stays in place
so drift resumes when the manager recovers.

On a first run, a failed manager prevents a baseline from being saved. Reconcile
exits 0 with a warning so you can rerun once every selected manager can list
packages. This avoids a partial baseline that would make the recovered manager's
whole inventory look like new drift.

```text
warning: failed to list installed for pipx: …; skipping drift detection for this manager
baseline not taken: 1 manager(s) could not list installed packages; rerun 'stamp reconcile' when all managers can list packages
```

Once a baseline exists, the healthy managers still reconcile:

```text
warning: failed to list installed for pipx: …; skipping drift detection for this manager
Discovered 1 new package(s):
  - ripgrep (dnf)
Tracked 1 package(s), 0 repository(ies)
```

For pipx, a missing Python interpreter is the usual cause; run `pipx repair`
(or `pipx reinstall-all`). When every selected manager fails, reconcile exits
non-zero instead of reporting a clean state.

### Missing manifest packages

Reconcile also warns when a tracked package is **no longer installed** —
removed directly via your native package manager (e.g. `sudo dnf remove htop`):

```text
warning: 1 manifest package(s) not installed: htop (dnf)
         run 'stamp ls --type missing' for the full list, or 'stamp restore' to reinstall
```

The warning fires on the no-drift and drift paths and is warning-only: nothing
is reinstalled and the manifest is untouched. The removal is still recorded in
the new snapshot (snapshots reflect reality; the manifest holds intent). Use
`stamp ls --type missing` to list everything missing and `stamp restore` to
reinstall.

```text
Discovered 1 new package(s):
  - ripgrep (dnf)
Discovered 1 new repository(ies):
  - codehaus-casa (copr)
Use `stamp reconcile` without --dry-run to track
```

### No drift

```bash
stamp reconcile
```

```text
No drift detected
```

If a manager was skipped, its warning appears above this line; `No drift
detected` covers only the managers that could list packages.

### Scoped to a manager

```bash
stamp reconcile -m dnf
```

Limits drift detection to a single manager.

### How it works

1. Takes a new snapshot of all packages across the managers that can list them;
   managers that fail are skipped with a warning
2. Compares against the last saved snapshot
3. Any new packages or repositories are detected as drift
4. Drift is auto-tracked into the manifest (or printed with `--dry-run`)

Packages and repositories already tracked in the manifest are **never**
reported as drift — reconcile is a fallback for *untracked* installations, so
`stamp install`/`stamp repo add` intent is respected and never re-discovered.

Reconcile is fully deterministic — no prompts, no decisions. It's the safety net for when you forget to use Stamp.

## Reconcile is a fallback

Reconcile exists to catch packages installed *outside* Stamp. The primary
workflow is to record intent from day one:

```bash
stamp install <pkg> -m <mgr>   # prefer this — intent is tracked immediately
stamp reconcile                # fallback for packages installed via the native manager
```

Every `stamp reconcile` run prints this reminder:

```text
note: reconcile is a fallback for packages installed outside stamp.
      prefer 'stamp install <pkg> -m <mgr>' so intent is tracked from day one.
```

For packages that already exist on the system, `stamp reinstall <pkg> -m <mgr>`
tracks intent directly without a full reconcile.

## Reliability notes

Not every package manager can reliably report "packages the user installed".
Each manager's `ListInstalled` is annotated, and `stamp reconcile` prints a note
when a manager's output is over-inclusive. These are always shown so unexpected
drift is not mistaken for real package changes:

| Reliability | Meaning | Managers |
|---|---|---|
| Reliable | Lists only user-installed packages | brew, flatpak, go, pipx, uv, npm, cargo, macports, **snap** (filtered) |
| Over-inclusive | Lists all installed packages (base OS + deps included). Output is consistent run-to-run, so baseline diffing stays safe, but reconcile may list system packages | apt, **dnf**, zypper, pacman, paru, yay |

Example output:

```text
note: dnf lists all installed packages; reconcile may detect system packages
note: snap lists all installed packages; reconcile may detect system packages
```

### dnf: dnf4 vs dnf5

- **dnf4/legacy** (RHEL/CentOS/Rocky): uses `dnf history userinstalled` — a
  transaction-based query that is precise.
- **dnf5** (Fedora 41+): `history userinstalled` does not exist; stamp falls
  back to `dnf repoquery --userinstalled`, the only documented dnf5 method.
  This returns base OS packages that Anaconda marks as user-installed (kernel,
  glibc, bash, etc.) — over-inclusive but **consistent run-to-run**, so
  baseline diffing stays safe (see [#176](https://github.com/rossijonas/stamp/issues/176)).
- The command binary is always respected (`m.cmd`) for `dnf`/`dnf5`. `yum`
  (RHEL 7) is special-cased: it invokes the standalone `repoquery` binary,
  since yum itself has neither a `history userinstalled` nor a `repoquery`
  subcommand.

### Snap

System snaps (`core*`, `gnome-*` runtimes, `snapd`, `gtk-common-themes`,
`snap-store`, `firmware-updater`, `bare`) are now filtered out of the listing.
Only user-installed apps surface in reconcile drift.

### Flatpak

Flatpak lists applications **and** app-kind extensions/plugins (e.g. OBS Studio
plugins like `com.obsproject.Studio.Plugin.BackgroundRemoval`), so reconcile
detects them when installed outside Stamp. Runtimes and runtime-kind extensions
(locale, debug, GPU driver refs) are excluded — no `org.gnome.Platform`-style
false positives.

## Automated Reconcile

Run reconcile automatically on a schedule so you never miss drift:

```bash
stamp auto-reconcile on                    # enable daily timer
stamp auto-reconcile on --period hourly    # check every hour
stamp auto-reconcile on -p weekly          # check once a week
stamp auto-reconcile off                   # disable timer
```

### Platform support

| OS | Timer system | Activation |
|----|-------------|------------|
| Linux | systemd user timer | `systemctl --user enable --now stamp-reconcile.timer` |
| macOS | launchd agent | `launchctl load ~/Library/LaunchAgents/dev.gostamp.stamp-reconcile.plist` |

The timer runs `stamp reconcile` at the configured interval and logs output to `/tmp/stamp-reconcile.log`. If your system doesn't support automatic timers (e.g., containers without systemd), you can install the timer files manually from the `contrib/` directory.
