---
---

# Integration Test Coverage

Stamp runs Docker-based integration tests across 7 Linux distributions plus a
dedicated toolchain image. Native-distro scripts test the native package manager
plus all cross-platform adapters; the toolchain script tests the user-space
toolchain adapters.

The Arch script also exercises `yay`: a deterministic shim checks search/update/install argv and flags, then it attempts a best-effort `yay-bin` install from the AUR as the non-root container user and runs search/info/check-update/install/remove, root refusal, the multiple-helper warning, and a paru→yay restore. If the AUR or build is unavailable, the real-helper checks are skipped.

## Test Matrix

| Distro | Script | Dockerfile | Native Adapter | Brew | Flatpak | Snap |
|--------|--------|------------|----------------|------|---------|------|
| Ubuntu (latest) | `ubuntu.sh` | `Dockerfile.ubuntu` | APT | ✓ search, install, remove | ✓ repo list, search, system install/remove | ⚠ guarded |
| Debian (latest) | `debian.sh` | `Dockerfile.debian` | APT | ✓ search, install, remove | ✓ repo list, search | ⚠ guarded |
| Fedora (latest) | `fedora.sh` | `Dockerfile.fedora` | DNF | ✓ search, install, remove | ✓ repo list, search | ⚠ guarded |
| CentOS Stream 10 | `centos.sh` | `Dockerfile.centos` | DNF | ✓ search, install, remove | ✓ repo list, search | ⚠ guarded |
| Rocky Linux 9 | `rocky.sh` | `Dockerfile.rocky` | DNF | ✓ search, install, remove | ✓ repo list, search | ⚠ guarded |
| Arch Linux | `arch.sh` | `Dockerfile.arch` | Pacman | ✓ search, install, remove | ✓ repo list, search | ⚠ guarded |
| openSUSE Tumbleweed | `opensuse.sh` | `Dockerfile.opensuse` | Zypper | ✓ search, install, remove | ✓ repo list, search | ⚠ guarded |
| Toolchain (Debian) | `toolchain.sh` | `Dockerfile.toolchain` | Go, Cargo, npm, Pipx, Uv | — | — | — |

## Cross-Platform Tests (native-distro scripts)

Each native-distro script validates a common set of features:

| Test Suite | What's Covered |
|------------|---------------|
| **doctor** | `stamp doctor` runs, shows managers, `--json` valid |
| **list** | `stamp list`, `stamp list --json` valid |
| **help** | All command `--help` outputs |
| **self-update** | `stamp self-update --check`, `stamp self-upgrade --check` |
| **root command** | `stamp` with no arguments |
| **JSON output** | doctor, list — all parseable via `python3 -m json.tool` |
| **aliases** | `add`, `rm`, `ls`, `uninstall`, `delete`, `del` |
| **shell completions** | `stamp completion --stdout bash`, valid bash syntax |

## Per-Distro Tests

| Distro | Native Adapter Operations |
|--------|--------------------------|
| Ubuntu | APT: search, install, remove, reinstall, repo add/remove/list |
| Debian | APT: search, install, remove, reinstall |
| Fedora | DNF: search, install, remove, reinstall, repo list |
| CentOS | DNF: search, install, remove, repo list; `yum` alias install/list/remove |
| Rocky | DNF: search, install, remove, repo list; `yum` alias install/list/remove |
| openSUSE | Zypper: search, install, remove |
| Arch | Pacman: search, install, remove |
| Toolchain | Go, Cargo, npm, Pipx, Uv: install, list, info, update, remove |

## Caveats & Known Gaps

### Snap (`snap list -m snap`, `snap search`)
- Snap requires `snapd` which needs `--privileged` + systemd in Docker.
- Our containers are unprivileged — snap tests are guarded by `command -v snap`.
- Tests run only on real Ubuntu machines where `snapd` is installed.
- On systems without `snap`, a message is printed and tests are skipped.

### Flatpak search (`stamp search Calculator -m flatpak`)
- First search downloads Flathub metadata cache — all integration scripts use `TIMEOUT=10`, so a slow first search is skipped.
- Cached on subsequent runs within the same image.

### Flatpak user scope
- `stamp install`/`remove` use the default system Flatpak installation; user-scope install is not supported.
- Unprivileged user-scope Flatpak install also fails in this container without a system D-Bus (`Could not connect`).
- Ubuntu tests system-scope install/remove as root via `sudo`; other distros remain repo list/search.
- Ubuntu wraps `flatpak install` with a test shim that adds `--no-deps`, so the test installs the app ref without the ~1.2 GB GNOME runtime. The app is still installed and removed for real.

### Brew install (`stamp install hello -m brew`)
- `hello` is GNU Hello ~100KB bottle.
- Requires Homebrew pre-installed (done in all Dockerfiles).

### MacPorts (macOS)
- MacPorts adapter implemented but not tested in CI (no macOS Docker runner available).
- Coverage relies on unit tests (mocked exec) and manual testing on real macOS machines.

### Toolchains
- `Dockerfile.toolchain` installs Go, Cargo, npm, Pipx, and Uv on Debian.
- `toolchain.sh` covers install, list, info, update, and remove for each adapter:
  Go (`github.com/rakyll/hey`), Cargo (`cargo-sort`), npm (`cowsay`),
  Pipx (`pycowsay`), and Uv (`ruff`).
- Runs as `tester` with NOPASSWD sudo so npm's global install path is exercised.

### What's NOT tested in integration tests
- **`stamp reconcile` on all distros**: Only tested on Ubuntu, Fedora, CentOS, Debian, Rocky.
- **`stamp restore` on all distros**: Only tested on Ubuntu, Fedora, CentOS, Rocky, Debian.
- **`stamp update` on all distros**: Only tested on Ubuntu, Fedora, CentOS, Debian, Rocky.
- **`stamp repo add/remove`**: Only tested on Ubuntu (PPA), Fedora/CentOS/Rocky (copr).
- **Error paths** (`--invalid` names, nonexistent packages): Only on Debian, Fedora, Ubuntu.

### Test Infrastructure
- Native-distro Dockerfiles use `USER linuxbrew` for Homebrew compatibility; the toolchain image uses `USER tester`.
- Root drops privileges with `runuser` in native-distro images; those Dockerfiles add a sudoers rule only for the `linuxbrew` test user. The toolchain image adds one for `tester`.
- Flatpak remotes are added per-user as `linuxbrew`; Ubuntu also adds a system remote for the root-scope install test.
- Native-distro scripts use `TIMEOUT_EXTRA=300`; Ubuntu uses `TIMEOUT_FLATPAK=600` for system Flatpak install/remove; the toolchain script uses `TIMEOUT_LONG=300` and `TIMEOUT_EXTRA=600`.
- Tests are orchestrated via GitHub Actions by a single matrixed workflow (`.github/workflows/integration.yml`), which builds `stamp` from source and runs after `CI` succeeds on a pull request (the PR head SHA) or on a push to `main`, or on manual dispatch with a `ref`.
