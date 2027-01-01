---
---

# Architecture Review — Stamp

**Date:** 2026-12-27
**HEAD:** `e93dbb1`
**Scope:** full repository (`cmd/stamp`, `internal/{cli,manager,state,manifest,backup}`)
**Method:** `solutions-architect` review (Well-Architected, Fowler, 12-Factor, FinOps, TOGAF) with tier-1 IT-books evidence from the local XERJ corpus (`books-arch`, `books-prac`, `books-lang`). XERJ locators are EPUB tuples (chapter, section, part, page), not line numbers.

---

## 1. Executive Summary

Stamp is a **well-governed modular monolith** with strong safety primitives: a fail-closed consent gate, a unified preview contract, a sysexits-based error model, 27 ADRs, 85 test files, and an 8-leg Docker integration matrix. Dependencies are minimal (`cobra`, `go-toml/v2`, `x/term`; `testify` for tests). The adapter layer (`internal/manager`) is a clean leaf: it imports no other internal package and isolates 15 native package managers behind one contract.

The primary structural risk is **asymmetric layering**:

- `internal/cli` (8,290 LOC, 42 files) mixes presentation, application orchestration, and infrastructure (self-update, auto-reconcile timers, flatpak polkit, man/docs, completion, config).
- `internal/state` imports `internal/manager` in the wrong direction (persistence depends on adapter types).
- Behavior options and mutable state travel through `context.WithValue`, package globals, and a process-global `rootCmd`.

Reliability gaps: snapshot writes are not atomic (#288), concurrent updates share stdin and interleave prompts (#278), and some tests depend on permission semantics that break under root (#287).

**Overall grade: B+ — solid foundations, boundary debt.** Separating presentation, application, and infrastructure, then inverting `state → manager`, are the next architectural steps.

---

## 2. Metric Snapshot (HEAD `e93dbb1`)

| Metric | Value |
|---|---|
| Internal packages | 5 (`cli`, `manager`, `state`, `manifest`, `backup`) |
| Non-test LOC | 16,683 total |
| `internal/cli` | 8,290 LOC / 42 files |
| `internal/manager` | 7,590 LOC / 24 files |
| `internal/state` | 358 LOC / 1 file |
| `internal/manifest` | 281 LOC / 1 file |
| `internal/backup` | 164 LOC / 1 file |
| Test files | 85 |
| ADRs | 27 |
| Supported managers | 15 (incl. `yay`, `paru`, `pacman`, toolchains) |
| Package import cycles | none (acyclic at Go package level) |
| Tokensave health | 7118/10000 |
| — Acyclicity | 0.5276 (385 edges in one call-graph SCC incl. tests/mocks) |
| — Depth | max chain 5 |
| — Modularity | 0.9935 |
| — Equality (Gini) | 0.6514 (extreme file-size inequality) |
| — Redundancy | 0 dead functions |
| DSM | 815 edges, density 0.0094, 23 clusters, largest cluster 94 |

Package dependency graph:

```
cmd/stamp -> internal/cli
internal/cli -> manager, manifest, state, backup
internal/state -> manager, backup          # inverted direction (see F4)
internal/manifest -> backup
internal/manager -> (stdlib only)          # leaf
internal/backup -> (stdlib only)           # leaf
```

---

## 3. Architecture Diagrams (C4)

### Level 1 — System Context

```mermaid
C4Context
    title Stamp — System Context
    Person(user, "Developer / sysadmin", "Installs, tracks, reconciles, restores packages")
    System(stamp, "Stamp CLI", "Single Go binary; wraps native package managers, tracks intent in manifest.toml")
    System_Ext(pm, "Native package managers", "dnf/yum, apt, brew, flatpak, snap, zypper, pacman/paru/yay, macports, pipx, uv, npm, cargo, go")
    System_Ext(xdg, "XDG state", "~/.config/stamp (config, manifest) + ~/.local/share/stamp (snapshots, backups)")
    System_Ext(sched, "OS scheduler", "systemd / launchd timers for auto-reconcile")
    System_Ext(gh, "GitHub Releases", "Self-update source (SHA-256 verified)")

    Rel(user, stamp, "runs commands")
    Rel(stamp, pm, "exec (no shell)")
    Rel(stamp, xdg, "reads/writes")
    Rel(stamp, sched, "installs/removes timer")
    Rel(stamp, gh, "checks/downloads release")
```

### Level 2 — Containers

```mermaid
C4Container
    title Stamp — Container View
    System(user, "User")
    Container(binary, "stamp binary", "Go 1.26, static", "cmd/stamp/main.go -> internal/cli.Execute()")
    Container_Ext(pm, "Package manager CLIs", "native binaries", "invoked via os/exec")
    ContainerDb(fs, "XDG files", "TOML / JSON / tar.gz", "config.toml, manifest.toml + backups, snapshots/*.json + backups")

    Rel(user, binary, "CLI")
    Rel(binary, pm, "adapter exec")
    Rel(binary, fs, "load/save/rotate")
```

### Level 3 — Components

```mermaid
C4Component
    title Stamp — Components
    Container_Boundary(cli, "internal/cli — presentation + orchestration + infrastructure (8,290 LOC, 42 files)") {
        Component(cmds, "Command handlers", "Cobra")
        Component(resolver, "Resolver (3-tier)", "manager + config")
        Component(consent, "Consent gate + preview", "fail-closed, ADR-015/016")
        Component(caps, "Capability type-assertions", "18 sites / 9 files")
        Component(cfg, "Config (LoadConfig/Default)", "embedded in cli")
        Component(infra, "Self-update, auto-reconcile, man/completion, flatpak polkit", "infrastructure concerns")
    }
    Container_Boundary(mgr, "internal/manager — adapters (7,590 LOC, 24 files, no internal imports)") {
        Component(adapter, "Adapter (20 methods)", "core + optional")
        Component(ifaces, "Capability interfaces", "Previewer, UpdatePhaser, Batch*, InstalledChecker, ...")
        Component(arch, "archHelper (pacman/paru/yay)", "shared Arch base")
        Component(spec, "Spec grammar", "per-manager regex -> Spec{Raw,Name}")
        Component(exec, "Executor + sudoCmd", "TTY-aware")
    }
    Container_Boundary(st, "internal/state (358 LOC)") {
        Component(snap, "Snapshot/Current/Diff/Save", "imports manager")
    }
    Container_Boundary(mf, "internal/manifest (281 LOC)") {
        Component(manifest, "TOML manifest + atomic save", "imports backup")
    }
    Container_Boundary(bk, "internal/backup (164 LOC)") {
        Component(policy, "Retention policy/rotate", "rotate/minage/maxage")
    }

    Rel(cmds, adapter, "core ops")
    Rel(cmds, caps, "optional ops")
    Rel(cmds, snap, "reconcile/restore")
    Rel(cmds, manifest, "load/save")
    Rel(cmds, cfg, "uses")
    Rel(resolver, cfg, "precedence/rules")
    Rel(snap, adapter, "Current(adapters)")
    Rel(manifest, policy, "backup rotation")
    Rel(spec, adapter, "validates specs for")
    Rel(arch, exec, "sudoCmd")
```

---

## 4. Component Deep Dive

### 4.1 Strengths

| Area | Assessment |
|---|---|
| Adapter boundary | `internal/manager` is a true leaf (stdlib only); 15 native managers behind one interface; `archHelper` shares pacman/paru/yay; `Spec{Raw,Name}` normalizes version/qualified specs into manifest identity. |
| Safety & consent | Fail-closed confirmation gate with preview contract (ADR-015/016), `WithYes` defense-in-depth at the adapter boundary, TTY-aware `sudo -n`, per-manager previews, `NO_COLOR`/stdout-stderr separation. |
| Error model | Sysexits categorized errors (ADR-018) at the exit boundary; sentinel categories (`ErrUsage`, `ErrData`, `ErrNoInput`, `ErrUnavailable`, `ErrCanTCreate`, `ErrConfig`). |
| Data ownership | Intent (manifest), baseline (snapshots), and backup retention policy are separate; manifest atomic save is the precedent for state (#288). Manifest→backup and state→backup are clean. |
| Governance | 27 ADRs, `spec.md`, auto-generated CLI docs (`tools/docgen`), docs CI, integration matrix, coverage workflow, 85 test files. |
| Dependency footprint | 4 direct dependencies (`cobra`, `go-toml/v2`, `x/term`, `testify`); single static binary, low supply-chain surface. |

### 4.2 Findings

| # | Finding | Severity | Related issue |
|---|---|---|---|
| F1 | Missing application/use-case layer — handlers own resolution, validation, consent, execution, manifest mutation, snapshot refresh, presentation (`install.go` 814 LOC). | High | #289 |
| F2 | `cli` is a god-package mixing presentation + application + infrastructure (config, self-update, auto-reconcile, polkit, man/docs, completion). | High | #297 |
| F3 | Fat `Adapter` contract — 20 methods, ~half optional; `ErrNotSupported` stubs. | High (structural) | #290 |
| F4 | Dependency direction `state → manager` — persistence imports adapter types and `[]manager.Adapter`. | High | #294 |
| F5 | Implicit dependencies via `context.WithValue` — 8 flags (`WithYes`, `WithCask`, `WithGroup`, `WithStreamIO`, `WithNoStdin`, `WithCombinedOutput`, `WithOutputPrefix`, `WithStdInString`). | Med-High | #292 |
| F6 | Global state and test seams — `rootCmd` singleton, `lookPath`, `isTerminal`, `isOutputTerminal`, `httpClient`, `execCommand`, `notifySigint`, `killJobGroup`, `forceExit`, `currentOS`, `osExecutable`, `githubAPI`, `resolvePkcheck`, `polkitChallenge`. | Med | #293 |
| F7 | Capability dispatch duplicated in CLI — 18 type-assertion sites across 9 files. | Med | #291 |
| F8 | Non-atomic snapshot write — `state.Save` uses `os.WriteFile` (manifest already atomic). | High (reliability) | #288 |
| F9 | Concurrent update prompt/stdin sharing — parallel managers share `os.Stdin`; polkit prompts interleave with live output. | Med-High | #278 |
| F10 | Config ownership in `cli` — `LoadConfig`/`DefaultConfigTOML` are in `internal/cli`; no `internal/config` package. | Low-Med | #298 |
| F11 | Large adapter files — dnf 637, brew 634, flatpak 579, apt 552 LOC (under cap, concern-mixed). | Low | #295 |
| F12 | Root-sensitive tests — `/root`, `/proc/1/root`, chmod-0500 assumptions across ~12 tests. | Low-Med | #287 |
| F13 | Metrics/tooling noise — tokensave flags executed shell helpers; Gini 0.6514. | Low | #296 |
| F14 | No architecture overview page/diagrams in docs — ADRs + spec exist, but no C4/container map for contributors. | Low | #299 |

---

## 5. Framework Evaluation

### Well-Architected (5 pillars)

- **Operational Excellence:** Strong CI matrix, ADRs, docgen, 85 test files. Weak: change cost concentrated in `cli`/`manager`; global seams and context flags make tests order-sensitive; no architecture map in docs (F14). → #289, #291–#293.
- **Reliability:** Strong consent/preview/error model and backups; gaps: non-atomic state save (F8/#288), prompt visibility/stdin sharing (F9/#278), root-sensitive tests (F12/#287).
- **Security:** Good posture — no-shell exec, input validators, fail-closed consent, SHA-256 self-update, TTY-aware sudo. Residual risks: root/EUID handling for AUR helpers (#262), shared stdin/prompt surface (#278), implicit context flags (F5/#292).
- **Cost Optimization (FinOps):** Runtime/hosting cost negligible (static binary, no cloud). Unit cost = engineering time: two packages hold ~95% of the code (cli + manager), Gini 0.6514. Sequence cheap high-leverage fixes (#288, #292, #293, #294) before the #289 extraction.
- **Performance Efficiency:** Parallel state collection, parallel updates, parallel restore; no perf bottlenecks identified. Startup performs binary lookups per adapter (minor).

### 12-Factor (analogous for a CLI)

- **III Config:** File/env-driven, but config lives inside `cli` and behavior options travel via context → explicit options (#292) + extract config (F10).
- **IV Backing services:** Native managers are external resources behind adapters — correct pattern; `state → manager` import weakens the port boundary (F4/#294).
- **V Build/release/run:** docgen + release workflow + self-update with checksum; good.
- **VI Processes:** Stateless processes except `rootCmd` singleton and package globals (F6/#293); shared stdin in parallel updates breaks isolation (F9/#278).
- **IX Disposability:** #288 atomic writes; backup rotation; otherwise good.
- **XI Logs:** stdout/stderr separation, prefixed streaming; no structured logging (acceptable for CLI).

### FinOps (Inform → Optimize → Operate)

- **Inform:** Maintainability metrics (LOC, Gini, import graph, type-assertion count) inform; do not gate on Gini alone (#296).
- **Optimize:** Order by cost/impact: #288 → #292/#293/#294 → #290/#291 → #289 → #295/#296.
- **Operate:** ADRs as decision log; add an architecture overview page and review cadence (F14).

### Fowler / TOGAF

- **Evolutionary architecture:** ADR culture (27) and seams (`manager`, `backup`, capability interfaces) are strong. Missing ADRs for the target boundaries in #289/#290/#294.
- **TOGAF ADM lens:** Business (portable intent tracking), Data (manifest/snapshots/config), Application (cli/manager/state/manifest/backup), Technology (Go, cobra, toml, Docker CI). Alignment is good except the application-layer boundary (F1/F2) and config ownership (F10).

---

## 6. XERJ Evidence (tier 1)

Citations use corpus index + book filename + XERJ EPUB locator.

- **Layered architecture / separation:** `books-arch / Software_Architecutre_Patterns_Atnipatterns_&_Pitfalls.epub:3,7,5,9` — layered architecture separates components into distinct layers, each with a technical responsibility.
- **SRP / size:** `books-prac / Clean Code (Robert C. Martin Series).epub:3,27,161,19` — one reason to change; guideline for class/module size.
- **Fat interface (ISP):** `books-prac / Clean Code (Robert C. Martin Series).epub:3,9,19,1` (G8 Too Much Information: small interfaces → low coupling; wide/deep interfaces raise coupling); `books-lang / The Go Programming Language (Addison-Wesley Professional Computing Series).epub:5,7,11,1` (keep interfaces narrow; don't add unnecessary interfaces).
- **Wrong level of abstraction:** `books-prac / Clean Code (Robert C. Martin Series).epub:21,27,35,3` (G6).
- **Implicit context dependencies:** `books-lang / learn-go-with-tests.epub:14,19,3,23` ("context.Value … Convenience is often the cause of bad code") and `…:16,5,15` (untyped map, no type safety, coupling of map keys).
- **Dependency direction / change propagation:** `books-prac / Clean Code (Robert C. Martin Series).epub:5,3,47,7` (low-level change forces signature changes at higher levels; rebuild/redeploy); `books-prac / The Pragmatic Programmer.epub:9,1,17,20` (unnecessary dependencies hard/expensive to maintain, unstable).
- **Global state & testability / DI:** `books-lang / writing_an_interpreter_in_go_1.6.epub:1,15,5,3` (fresh environment avoids global-state bugs by test order); `books-lang / learn-go-with-tests.epub:5,28,18,20`; `books-prac / Clean Code (Robert C. Martin Series).epub:3,7,5,37` and `:3,7,5,129` (DI / composition).
- **Reliability (crash-safe writes):** `books-arch / srs-epub.epub:27,1,12,15` (POSIX crash-safe replacement; renameat2 `RENAME_EXCHANGE`).
- **Testing discipline:** `books-arch / srs-epub.epub:3,7,5,9` (fast, reliable, hermetic unit tests); `books-prac / Clean Code (Robert C. Martin Series).epub:13,5,25,17` (F.I.R.S.T.).
- **Static analysis limits / dead code:** `books-arch / srs-epub.epub:7,3,5,1`; `books-prac / Clean Code (Robert C. Martin Series).epub:5,3,11,24` (G9 dead code = not executed).
- **Cohesion:** `books-arch / Software_Architecutre_Patterns_Atnipatterns_&_Pitfalls.epub:5,33,3,11` (functional cohesion definition).

No literal hit for the phrase "Interface Segregation Principle" in the corpus; adjacent primary-source support is used above.

---

## 7. Roadmap

1. **Reliability first (cheap, high leverage):** #288 atomic `state.Save`; #287 root-safe tests; #278 prompt visibility/auth-phase separation; CI harness fix #281.
2. **Contract cleanup (ADR-backed):** #292 typed options; #293 injected deps/per-test root; #294 local `Lister` + neutral repo type; #290 capability interfaces.
3. **Boundary extraction:** #291 capability resolver; #289 use-case layer (slice per command); F2 (#297) extract infrastructure services; F10 (#298) extract `internal/config`.
4. **Cleanup & docs:** #295 adapter splits after #289/#290; #296 tooling/DRY shell helpers; F14 (#299) architecture overview + ADRs for #289/#290/#294.

---

## 8. Related Issues

| Finding | Issue |
|---|---|
| F1 missing use-case layer | #289 |
| F2 `cli` mixes infrastructure | #297 |
| F3 fat `Adapter` interface | #290 |
| F4 `state → manager` direction | #294 |
| F5 context behavior flags | #292 |
| F6 global test seams | #293 |
| F7 capability dispatch | #291 |
| F8 non-atomic snapshot save | #288 |
| F9 concurrency prompt/stdin sharing | #278 |
| F10 config owned by `cli` | #298 |
| F11 large adapter files | #295 |
| F12 root-sensitive tests | #287 |
| F13 tokensave false positives / Gini | #296 |
| F14 missing architecture overview docs | #299 |

New issues created from this review: #297 (F2 infrastructure extraction), #298 (F10 config extraction), #299 (F14 architecture overview docs).

---

## 9. Notes

- **Package cycles:** `go list` confirms the Go package import graph is acyclic. Tokensave's acyclicity score (0.5276; 385 edges) reflects one large SCC in its call/reference graph that includes test and mock files, not compile-time import cycles.
- **Locator convention:** XERJ citations above are EPUB locator tuples, not file line numbers.
- **Metrics source:** LOC/file counts from `wc -l` and `find` at HEAD `e93dbb1`; health/Gini/DSM from tokensave.
