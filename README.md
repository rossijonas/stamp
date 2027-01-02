<p align="center">
  <picture>
    <source srcset="docs/media/stamp-wordmark-white.svg" media="(prefers-color-scheme: dark)">
    <source srcset="docs/media/stamp-wordmark-black.svg" media="(prefers-color-scheme: light)">
    <img src="docs/media/stamp-wordmark-black.svg" alt="Stamp" width="300">
  </picture>
</p>

<p align="center"><strong>One manifest. Every package manager.</strong></p>

<p align="center">Install, track, and restore packages without changing your tools.</p>

<p align="center">
  <a href="https://github.com/rossijonas/stamp/actions/workflows/ci.yml"><img src="https://github.com/rossijonas/stamp/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/rossijonas/stamp/actions/workflows/integration.yml"><img src="https://github.com/rossijonas/stamp/actions/workflows/integration.yml/badge.svg" alt="Integration Tests"></a>
  <a href="https://github.com/rossijonas/stamp/releases/latest"><img src="https://img.shields.io/github/v/release/rossijonas/stamp?style=flat-square&amp;color=525252" alt="Release"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=rossijonas_stamp"><img src="https://sonarcloud.io/api/project_badges/measure?project=rossijonas_stamp&amp;metric=alert_status" alt="Quality gate status"></a>
  <a href="https://sonarcloud.io/summary/new_code?id=rossijonas_stamp"><img src="https://sonarcloud.io/api/project_badges/measure?project=rossijonas_stamp&amp;metric=coverage" alt="Coverage"></a>
  <a href="https://pkg.go.dev/github.com/rossijonas/stamp"><img src="https://pkg.go.dev/badge/github.com/rossijonas/stamp.svg" alt="Go Reference"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-525252.svg?style=flat-square" alt="License"></a>
</p>

---

## Intro

Stamp wraps 15 package managers into one CLI. Install, track, and restore packages without changing the tools you already use.

Full documentation lives at [gostamp.dev](https://gostamp.dev).

## Quick start

### Install

```bash
curl -fsSL https://gostamp.dev/install | bash
```

If `~/.local/bin` is not on your `PATH`, follow the [PATH setup](https://gostamp.dev/getting-started/installation.html#path-setup) steps before running setup.

### Run setup

```bash
stamp setup
```

Installs shell completions and man pages, creates your manifest and baseline snapshot, and runs `stamp doctor`.

### Track packages

```bash
stamp install htop
```

Use `stamp reconcile` to track packages installed outside Stamp.

### Restore anywhere

```bash
cp manifest.toml ~/.config/stamp/
stamp restore -y
```

See [Installation](https://gostamp.dev/getting-started/installation.html), [Setup](https://gostamp.dev/usage/setup.html), [Usage](https://gostamp.dev/usage/), and the [CLI Reference](https://gostamp.dev/usage/stamp.html).

## Supported managers

Stamp registers a manager only when its executable is on `$PATH`.

`apt`, `dnf`, `brew`, `flatpak`, `snap`, `zypper`, `pacman`, `paru`, `yay`, `macports`, `cargo`, `npm`, `pipx`, `uv`, `go`.

See [Supported Managers](https://gostamp.dev/getting-started/supported-managers.html) and the [OS × Manager Matrix](docs/history/os-manager-matrix.md).

## Core capabilities

- **Intent tracking** with `manifest.toml`: every intentional install is recorded without dependency noise.
- **Drift detection** with `stamp reconcile`: discover packages installed outside Stamp and add them to the manifest.
- **One-command restore** with `stamp restore`: rebuild repositories and packages on a new machine.
- **One interface** across 15 package managers.
- **Repository management**: add, list, trust, and remove PPAs, taps, and remotes with `stamp repo` and `stamp tap`.
- **Native features**: Homebrew casks, `stamp provides`, `stamp autoremove`, cache cleanup, and version pinning with `stamp hold`.
- **Aliases**: `stamp show`, `stamp outdated`, and `stamp tap` match native manager syntax.
- **Notes and docs**: `--note` records why; `stamp man` and `stamp completion` ship self-contained docs.
- **UNIX behavior**: XDG paths, `NO_COLOR`, strict stdout/stderr, and TTY-aware sudo.

Explore the [Feature Reference](docs/project/features.md) and [Aliases Matrix](docs/usage/aliases.md).

## Compatibility

Stamp runs on Linux and macOS. Windows support is planned.

See the [OS × Manager Matrix](docs/history/os-manager-matrix.md) and [Integration Test Coverage](docs/INTEGRATION_TEST_COVERAGE.md).

Quality dashboards: [SonarCloud](https://sonarcloud.io/summary/new_code?id=rossijonas_stamp) and [Codecov](https://codecov.io/gh/rossijonas/stamp).

## Architecture & Vision

Read the [Project Vision](docs/project/about.md), [Technical Specs](docs/project/spec.md), and [Architecture Decisions](docs/decisions/).

## Support & Contributing

- **Bug reports and feature requests**: [open an issue](https://github.com/rossijonas/stamp/issues/new/choose) using the provided forms.
- **Security issues**: report privately per [SECURITY.md](SECURITY.md); do not open a public issue.
- **Questions and help**: see [SUPPORT.md](SUPPORT.md) and the [documentation](https://gostamp.dev).
- **Contributing**: see [CONTRIBUTING.md](CONTRIBUTING.md).
- **Code of Conduct**: see [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
