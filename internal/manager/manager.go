package manager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/rossijonas/stamp/internal/repository"
)

var validPkgNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_\-\.\+]*$`)

// ValidatePackageName ensures the package name is safe to pass to a shell command.
// It prevents arguments that start with '-' and restricts characters to a safe set.
func ValidatePackageName(pkg string) error {
	if strings.HasPrefix(pkg, "-") {
		return fmt.Errorf("invalid package name %q: cannot start with '-'", pkg)
	}
	if !validPkgNameRegex.MatchString(pkg) {
		return fmt.Errorf("invalid package name %q: contains invalid characters", pkg)
	}
	return nil
}

var validModulePathRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_\-\.\+/]*$`)

// validBrewPkgRegex matches a Homebrew formula reference: a bare name, or a
// tap-qualified owner/tap/formula (1-3 slash-separated segments). It rejects a
// leading '-' (flag injection) and empty segments.
var validBrewPkgRegex = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_\-\.\+]*(/[a-zA-Z0-9_][a-zA-Z0-9_\-\.\+]*){0,2}$`)

// ValidateBrewPackageName validates a Homebrew formula reference, permitting
// the tap-qualified owner/tap/formula form. The name is passed to brew as an
// argument (no shell interpolation), so '/' is safe.
func ValidateBrewPackageName(pkg string) error {
	if strings.HasPrefix(pkg, "-") {
		return fmt.Errorf("invalid package name %q: cannot start with '-'", pkg)
	}
	if !validBrewPkgRegex.MatchString(pkg) {
		return fmt.Errorf("invalid package name %q: contains invalid characters", pkg)
	}
	return nil
}

// validNpmPkgRegex matches an npm package spec: an optional @scope/ prefix,
// a name, and an optional @version suffix (tag, semver, or range).
var validNpmPkgRegex = regexp.MustCompile(`^(@[A-Za-z0-9_][A-Za-z0-9._-]*/)?[A-Za-z0-9_][A-Za-z0-9._-]*(@[A-Za-z0-9._^~<>=|*+-]+)?$`)

// npmBareScopeRegex matches the scoped form minus the required '@' prefix, so
// validation can suggest the fix instead of a generic invalid-character error.
var npmBareScopeRegex = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*/[A-Za-z0-9_][A-Za-z0-9._-]*(@[A-Za-z0-9._^~<>=|*+-]+)?$`)

// ValidateNpmPackageName validates an npm package spec: a bare name,
// @scope/name, or either form suffixed with @tag/@version/@range. The spec is
// passed to npm as a single argument (no shell), so '@', '/', and version-range
// characters are safe; a leading '-' is still rejected as flag injection.
func ValidateNpmPackageName(spec string) error {
	if strings.HasPrefix(spec, "-") {
		return fmt.Errorf("invalid package name %q: cannot start with '-'", spec)
	}
	if strings.HasSuffix(spec, "@") {
		return fmt.Errorf("invalid package name %q: missing version after '@'", spec)
	}
	if strings.Contains(npmSpecName(spec), "..") || !validNpmPkgRegex.MatchString(spec) {
		if npmBareScopeRegex.MatchString(spec) {
			return fmt.Errorf("invalid package name %q: scoped npm packages require an \"@\" prefix (did you mean %q?)", spec, "@"+spec)
		}
		return fmt.Errorf("invalid package name %q: contains invalid characters", spec)
	}
	return nil
}

// npmSpecName strips an npm @version suffix. The scope's leading '@' is kept:
// only a later '@' separates the version.
func npmSpecName(spec string) string {
	if atIdx := strings.LastIndex(spec, "@"); atIdx > 0 {
		return spec[:atIdx]
	}
	return spec
}

// TrackedName returns the manifest identity for a package spec. It delegates
// to ParseSpecForManager; invalid or unresolved specs fall back to the raw
// string so callers keep their existing error path.
func TrackedName(managerName, spec string) string {
	parsed, err := ParseSpecForManager(managerName, spec)
	if err != nil {
		if managerName == "npm" {
			return npmSpecName(spec)
		}
		return spec
	}
	return parsed.Name
}

// BatchInstaller is implemented by adapters whose native install command
// accepts multiple packages in one invocation (e.g. `dnf install a b`). The
// CLI type-asserts this interface for `stamp install <a> <b> -m <manager>`;
// adapters without it reject multi-package installs. See issue #185.
type BatchInstaller interface {
	InstallMany(ctx context.Context, pkgs ...string) error
}

// BatchRemover is the remove-side counterpart of BatchInstaller.
type BatchRemover interface {
	RemoveMany(ctx context.Context, pkgs ...string) error
}

// BatchReinstaller is the reinstall-side counterpart of BatchInstaller. Some
// adapters omit it even when they batch install/remove: snap has no native
// batch reinstall (reinstall = remove + install), so multi-package reinstall
// stays single-only there.
type BatchReinstaller interface {
	ReinstallMany(ctx context.Context, pkgs ...string) error
}

// InstalledChecker is implemented by adapters that can verify package
// presence against the actual system state — including packages installed as
// dependencies or under different concrete names (provides aliases). The CLI
// type-asserts this interface for missing-package detection (doctor,
// `stamp ls --type missing`); adapters without it fall back to matching
// manifest names against ListInstalled output.
type InstalledChecker interface {
	CheckInstalled(ctx context.Context, pkgs []string) ([]string, error)
}

// InstalledNameResolver is implemented by adapters that can map a requested
// spec to the native package name an install actually added. The CLI calls it
// after a successful install/reinstall and records the returned name, so the
// manifest holds native identity (e.g. dnf resolving "yarn" to
// "nodejs-corepack"). Adapters without it keep the requested spec.
type InstalledNameResolver interface {
	ResolveInstalledName(ctx context.Context, spec string) (string, error)
}

// BinaryReporter is implemented by adapters whose executable name differs from
// Name(): a fallback binary (apt → apt-get, dnf → yum) or a differently named
// command (macports → port). Doctor uses it to report the real path. Adapters
// without it are looked up by Name().
type BinaryReporter interface {
	Binary() string
}

// TapTrustManager is implemented by adapters that can manage whole-tap trust
// (Homebrew 6.0.0+). The CLI type-asserts this interface for
// `stamp repo trust`/`stamp repo untrust`; only brew implements it today.
type TapTrustManager interface {
	Trust(ctx context.Context, name string) error
	Untrust(ctx context.Context, name string) error
}

// validatePackages validates every spec in a batch through the manager's
// registry before any native command runs.
func validatePackages(managerName string, pkgs []string) error {
	for _, p := range pkgs {
		if err := ValidateSpecForManager(managerName, p); err != nil {
			return err
		}
	}
	return nil
}

// batchArgs appends pkgs to a fixed arg prefix, preserving the caller's slice.
func batchArgs(args []string, pkgs []string) []string {
	out := make([]string, 0, len(args)+len(pkgs))
	out = append(out, args...)
	return append(out, pkgs...)
}

// ValidateModulePath ensures the module path is safe for go install.
// Allows full module paths (e.g., github.com/example/tool) but blocks
// shell metacharacters via the regex character class.
func ValidateModulePath(pkg string) error {
	if len(pkg) == 0 {
		return fmt.Errorf("invalid module path: cannot be empty")
	}
	if !strings.Contains(pkg, "/") {
		return fmt.Errorf("go install requires a full module path (e.g., github.com/example/tool)")
	}
	if !validModulePathRegex.MatchString(pkg) {
		return fmt.Errorf("invalid module path %q: contains invalid characters", pkg)
	}
	return nil
}

// ValidatePackageForManager dispatches to the per-manager registry.
func ValidatePackageForManager(managerName, pkg string) error {
	return ValidateSpecForManager(managerName, pkg)
}

// RepositoryInfo holds the name and URL of a third-party repository.
type RepositoryInfo = repository.Info

// UpdateInfo holds the package name and version details for available updates.
type UpdateInfo struct {
	Package          string `json:"package"`
	CurrentVersion   string `json:"current_version,omitempty"`
	AvailableVersion string `json:"available_version,omitempty"`
}

// ErrCheckUnsupported is returned by UpdateChecker.CheckUpdate when a native
// check command is conditionally unavailable, and by the CLI when an adapter
// does not implement UpdateChecker.
var ErrCheckUnsupported = errors.New("check not supported")

// ErrNotSupported is returned by adapter methods that are not supported
// by a particular package manager (e.g. provides, autoremove).
var ErrNotSupported = errors.New("not supported")

// ErrInstalledNameUnresolved is returned by InstalledNameResolver when a
// successful install cannot be mapped to a single native package name.
var ErrInstalledNameUnresolved = errors.New("installed package name could not be resolved")

// ErrConfirmationRequired is returned by destructive adapter methods when the
// context carries no explicit operator consent (see WithYes). The CLI is the
// only layer that sets consent, so any direct adapter invocation without it
// fails closed instead of mutating the system.
var ErrConfirmationRequired = errors.New("confirmation required")

// exitCodeFromError attempts to extract a process exit code from an error.
// Returns -1 if the error is not an *exec.ExitError or has no process state.
func exitCodeFromError(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

// ReconcileReliability describes how trustworthy a manager's ListInstalled
// output is for drift detection. Adapters implement ReliabilityReporter to
// annotate themselves; reconcile surfaces this to the user.
type ReconcileReliability int

const (
	// ReliabilityReliable means ListInstalled returns only user-installed packages
	// (e.g. brew leaves --installed-on-request, pipx/uv/go tool listings).
	ReliabilityReliable ReconcileReliability = iota
	// ReliabilityOverInclusive means ListInstalled returns ALL installed packages
	// including the base OS and dependencies. Output is consistent run-to-run,
	// so baseline diffing stays safe, but reconcile may list system packages.
	ReliabilityOverInclusive
	// ReliabilityKnownUnreliable means ListInstalled output is inconsistent between
	// runs, producing false-positive drift. Must be fixed, not just documented.
	ReliabilityKnownUnreliable
)

// ReliabilityReporter is implemented by adapters whose ListInstalled output
// needs a reliability annotation for reconcile. Optional — absent means
// ReliabilityReliable.
type ReliabilityReporter interface {
	ReconcileReliability() ReconcileReliability
}

// Holder is implemented by adapters that can pin and inspect package versions.
type Holder interface {
	// Hold pins a package at its current version to prevent upgrades.
	Hold(ctx context.Context, pkg string) error

	// Unhold removes a version pin, allowing the package to be upgraded.
	Unhold(ctx context.Context, pkg string) error

	// ListHeld returns the list of currently held/pinned packages.
	ListHeld(ctx context.Context) ([]string, error)
}

// ProvidesReporter is implemented by adapters that support Provides queries.
type ProvidesReporter interface {
	// Provides searches for which package provides the given file.
	// Returns the raw output lines from the native command.
	Provides(ctx context.Context, query string) ([]string, error)
}

// AutoRemover is implemented by adapters that can remove orphaned dependencies.
type AutoRemover interface {
	// AutoRemove removes orphaned/unused dependencies.
	// If dryRun is true, returns the list of packages that would be removed
	// without actually removing them.
	AutoRemove(ctx context.Context, dryRun bool) ([]string, error)
}

// Cleaner is implemented by adapters that can clean locally cached package files.
type Cleaner interface {
	// Clean removes locally cached package files (e.g. download cache).
	// If dryRun is true, returns what would be cleaned without deleting.
	Clean(ctx context.Context, dryRun bool) ([]string, error)
}

// UpdateChecker is implemented by adapters that can report available updates.
type UpdateChecker interface {
	// CheckUpdate returns a list of available updates for this manager.
	// If pkg is non-empty, scopes the check to that package.
	// Returns err = nil + empty slice if up to date.
	// Returns ErrCheckUnsupported for conditional unsupported cases.
	CheckUpdate(ctx context.Context, pkg string) ([]UpdateInfo, error)
}

// DoctorReporter is implemented by adapters that have native diagnostics.
type DoctorReporter interface {
	// Doctor runs the native diagnostic command for the package manager.
	Doctor(ctx context.Context) (string, error)
}

// Adapter is the core 12-method contract implemented by every package manager.
// Optional operations live in Holder, ProvidesReporter, AutoRemover, Cleaner,
// UpdateChecker, and DoctorReporter.
type Adapter interface {
	// Name returns the identifier of the package manager (e.g., "dnf", "brew").
	Name() string

	// ListInstalled returns a list of packages currently installed by this manager.
	// For MVP, this just returns the package names.
	ListInstalled(ctx context.Context) ([]string, error)

	// ListRepos returns a list of third-party repositories or taps currently configured.
	ListRepos(ctx context.Context) ([]RepositoryInfo, error)

	// Install executes the native installation command for the given package.
	Install(ctx context.Context, pkg string) error

	// Reinstall executes the native reinstallation command for the given package.
	Reinstall(ctx context.Context, pkg string) error

	// Remove executes the native removal command for the given package.
	Remove(ctx context.Context, pkg string) error

	// Search queries the native package manager for the given package name.
	Search(ctx context.Context, query string) ([]string, error)

	// AddRepo adds a third-party repository or tap.
	AddRepo(ctx context.Context, name, url string) error

	// RemoveRepo removes a tracked repository.
	RemoveRepo(ctx context.Context, name string) error

	// Info queries the native package manager for details on the given package.
	Info(ctx context.Context, pkg string) (string, error)

	// Update runs the native system upgrade command for this package manager.
	// If pkg is non-empty, updates only that package instead of all packages.
	Update(ctx context.Context, pkg string) error

	// Refresh syncs the package manager's metadata (e.g., apt update, pacman -Sy).
	// Called once before CheckUpdate to ensure fresh results.
	// Returns nil for managers that do not require explicit refresh.
	Refresh(ctx context.Context) error
}

// Preview describes what a destructive operation would do, rendered by the
// adapter from its native dry-run. Interpretation is fully adapter-owned — the
// CLI renders Output verbatim and never parses vendor output.
type Preview struct {
	// Output is the verbatim combined stdout+stderr of the native dry-run,
	// including the transaction display a manager like dnf prints before an
	// assume-no abort.
	Output string
	// Noop reports that no transaction would occur (e.g. the package is
	// already installed and up to date). The CLI fails fast without prompting.
	Noop bool
}

// Previewer is an optional capability interface implemented by adapters that
// can render a native transaction preview (dry-run) before a destructive
// operation. Preview methods MUST NOT modify system state — they only display
// what a real operation would do.
type Previewer interface {
	// PreviewInstall previews installing pkg.
	PreviewInstall(ctx context.Context, pkg string) (Preview, error)
	// PreviewRemove previews removing pkg.
	PreviewRemove(ctx context.Context, pkg string) (Preview, error)
	// PreviewReinstall previews reinstalling pkg.
	PreviewReinstall(ctx context.Context, pkg string) (Preview, error)
}

// UpdatePhaser is an optional capability interface for adapters whose update
// covers two installations with different privilege needs: a prompt-free user
// phase and an optionally authenticated system phase. The CLI runs the user
// phase in parallel with other managers, then serializes system phases behind
// an auth banner so polkit/sudo prompts never interleave with other output.
type UpdatePhaser interface {
	// UpdateUser updates user-scoped packages without authentication.
	UpdateUser(ctx context.Context, pkg string) error
	// UpdateSystem updates system-scoped packages; may require polkit.
	UpdateSystem(ctx context.Context, pkg string) error
	// CheckUser lists user-scoped updates without authentication.
	CheckUser(ctx context.Context, pkg string) ([]UpdateInfo, error)
	// CheckSystem lists system-scoped updates; may require polkit.
	CheckSystem(ctx context.Context, pkg string) ([]UpdateInfo, error)
	// HasSystemRefs reports whether pkg (or any package when pkg is empty) is
	// installed at system scope. It performs no authenticated operation.
	HasSystemRefs(ctx context.Context, pkg string) (bool, error)
}

// yesKey is the context key for operator consent (see WithYes).
type yesKey struct{}

// WithYes returns a context that marks explicit operator consent for a
// destructive operation. Only the CLI confirmation gate sets this, and only
// after the user confirmed or passed -y/--yes.
func WithYes(ctx context.Context) context.Context {
	return context.WithValue(ctx, yesKey{}, true)
}

// isYes reports whether the context carries explicit operator consent.
func isYes(ctx context.Context) bool {
	v, _ := ctx.Value(yesKey{}).(bool)
	return v
}

// requireConsent returns ErrConfirmationRequired when the context carries no
// explicit operator consent. Destructive adapter methods call it first.
func requireConsent(ctx context.Context) error {
	if !isYes(ctx) {
		return ErrConfirmationRequired
	}
	return nil
}

func init() {
	managerAliases = map[string]string{
		"yum": "dnf",
	}
}

var managerAliases map[string]string

// managerEquivalents groups managers that can substitute for each other. The
// requested name comes first, then the preferred alternatives.
var managerEquivalents = map[string][]string{
	"dnf":    {"dnf", "yum"},
	"pacman": {"pacman", "paru", "yay"},
	"paru":   {"paru", "yay", "pacman"},
	"yay":    {"yay", "paru", "pacman"},
}

// Equivalents returns the candidate manager names for name, exact first, then
// interchangeable managers (AUR helpers, yum/dnf). The returned slice is a copy.
func Equivalents(name string) []string {
	if resolved, ok := managerAliases[name]; ok {
		return []string{name, resolved}
	}
	if group, ok := managerEquivalents[name]; ok {
		return slices.Clone(group)
	}
	return []string{name}
}

// Matches reports whether name is the requested manager or one of its
// interchangeable equivalents.
func Matches(name, requested string) bool {
	return slices.Contains(Equivalents(requested), name)
}

// ResolveManager resolves the manager name, including aliases (e.g. "yum" → "dnf").
func ResolveManager(name string) string {
	if resolved, ok := managerAliases[name]; ok {
		return resolved
	}
	return name
}

// parseLines splits byte output by newline and removes empty strings.
func parseLines(output []byte) []string {
	lines := bytes.Split(output, []byte("\n"))
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			result = append(result, string(trimmed))
		}
	}
	return result
}
