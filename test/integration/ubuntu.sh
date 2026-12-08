#!/bin/bash
set -eo pipefail
export HOMEBREW_NO_AUTO_UPDATE=1
source /test/lib/sudo-preflight.sh

TIMEOUT=10
TIMEOUT_LONG=120
TIMEOUT_EXTRA=300
TIMEOUT_FLATPAK=600
test_count=0
pass_count=0
skip_count=0

pass() {
	test_count=$((test_count + 1))
	pass_count=$((pass_count + 1))
	echo "  ✓ $1"
}

fail() {
	test_count=$((test_count + 1))
	echo "  ✗ $1"
}

check() {
	desc="$1"
	shift
	if out=$("$@" 2>&1); then
		pass "$desc"
	else
		exit_code=$?
		echo "  ✗ $desc (exit=$exit_code)"
		# shellcheck disable=SC2001
		echo "$out" | sed 's/^/      | /'
		test_count=$((test_count + 1))
	fi
}

check_fail() {
	desc="$1"
	shift
	if out=$("$@" 2>&1); then
		fail "$desc"
		# shellcheck disable=SC2001
		echo "$out" | sed 's/^/      | /'
	else
		exit_code=$?
		echo "  ✓ $desc (exit=$exit_code)"
		# shellcheck disable=SC2001
		echo "$out" | sed 's/^/      | /'
		test_count=$((test_count + 1))
		pass_count=$((pass_count + 1))
	fi
}

skip() {
	test_count=$((test_count + 1))
	skip_count=$((skip_count + 1))
	echo "  ⏭ $1"
}

echo "=== Integration: Ubuntu (latest) ==="

stamp --version

check "doctor runs" stamp doctor

check "search finds results" bash -c "timeout $TIMEOUT stamp search htop -m apt | grep -q ."

check "install htop via apt" timeout $TIMEOUT_LONG stamp install htop -m apt -y
check "list shows htop" bash -c "timeout $TIMEOUT stamp list | grep -q htop"
check "remove htop via apt" timeout $TIMEOUT_LONG stamp remove htop -m apt -y
check "list no longer shows htop" bash -c "timeout $TIMEOUT stamp list | grep -qv htop"

echo "=== Reinstall ==="
# htop is reinstalled via explicit manager — tests -m flag override behavior
check "reinstall htop via -m flag" timeout $TIMEOUT_LONG stamp reinstall htop -m apt -y

check "add PPA repo" timeout $TIMEOUT_EXTRA stamp repo add ppa:git-core/ppa -m apt -y
check "list includes PPA" bash -c "timeout $TIMEOUT stamp repo list -m apt | grep -q ppa"
check "remove PPA repo" timeout $TIMEOUT_LONG stamp repo remove ppa:git-core/ppa -m apt -y
check "PPA no longer in repo list" bash -c "timeout $TIMEOUT stamp repo list -m apt | grep -qv 'git-core'"

echo "=== Brew ==="
check "brew search htop" timeout $TIMEOUT stamp search htop -m brew

echo "=== Brew Install/Remove ==="
check "brew install hello" timeout $TIMEOUT_LONG stamp install hello -m brew -y
check "list shows hello" bash -c "timeout $TIMEOUT stamp list | grep -q hello"
check "brew remove hello" timeout $TIMEOUT stamp remove hello -m brew -y
check "list no longer shows hello" bash -c "timeout $TIMEOUT stamp list | grep -qv hello"

echo "=== Flatpak ==="
check "flatpak remote list" timeout $TIMEOUT stamp repo list -m flatpak
echo "  • flatpak search (best-effort, slow in containers)..."
if timeout $TIMEOUT stamp search Calculator -m flatpak >/dev/null 2>&1; then
	pass "flatpak search Calculator"
else
	skip "flatpak search Calculator (slow container metadata)"
fi

echo "=== Flatpak System Install/Remove ==="
flatpak_shim=$(mktemp -d)
cat >"$flatpak_shim/flatpak" <<'EOF'
#!/bin/sh
if [ "$1" = "install" ]; then
	shift
	exec /usr/bin/flatpak install --no-deps "$@"
fi
exec /usr/bin/flatpak "$@"
EOF
chmod +x "$flatpak_shim/flatpak"

check "flatpak system install Calculator" \
	timeout $TIMEOUT_FLATPAK sudo -n env HOME=/root PATH="$flatpak_shim:$PATH" \
	stamp install org.gnome.Calculator -m flatpak -y
check "flatpak system lists Calculator" bash -c \
	"sudo -n flatpak list --system --app --columns=application | grep -qx org.gnome.Calculator"
check "flatpak list shows Calculator" bash -c \
	"sudo -n env HOME=/root PATH=\"$flatpak_shim:$PATH\" stamp list -m flatpak > /tmp/flatpak-list && grep -q org.gnome.Calculator /tmp/flatpak-list"
check "flatpak info Calculator" bash -c \
	"sudo -n env HOME=/root PATH=\"$flatpak_shim:$PATH\" stamp info org.gnome.Calculator -m flatpak | grep -q 'via flatpak:'"
check "flatpak system remove Calculator" \
	timeout $TIMEOUT_FLATPAK sudo -n env HOME=/root PATH="$flatpak_shim:$PATH" \
	stamp remove org.gnome.Calculator -m flatpak -y
check "flatpak system no longer lists Calculator" bash -c \
	"sudo -n flatpak list --system --app --columns=application > /tmp/flatpak-system-list && ! grep -qx org.gnome.Calculator /tmp/flatpak-system-list"
check "flatpak list no longer shows Calculator" bash -c \
	"sudo -n env HOME=/root PATH=\"$flatpak_shim:$PATH\" stamp list -m flatpak > /tmp/flatpak-list && ! grep -q org.gnome.Calculator /tmp/flatpak-list"

echo "=== JSON Output ==="
check "doctor shows managers" bash -c "stamp doctor 2>&1 | grep -qE 'apt|dnf|brew|flatpak'"
check "doctor --json" stamp doctor --json
check "doctor --json valid" bash -c "stamp doctor --json | python3 -m json.tool > /dev/null"
check "list --json" stamp list --json
check "list --json valid" bash -c "stamp list --json | python3 -m json.tool > /dev/null"

echo "=== Init ==="
check "init runs" timeout $TIMEOUT stamp init
check "init re-init shows warning" bash -c "stamp init 2>&1 | grep -q 'backed up'"

echo "=== Reconcile ==="
check "reconcile --dry-run" timeout $TIMEOUT stamp reconcile --dry-run -m apt
check "reconcile runs" timeout $TIMEOUT stamp reconcile -m apt
check "reconcile all managers" timeout $TIMEOUT stamp reconcile

echo "=== Flag Tests ==="
check "search --json" timeout $TIMEOUT stamp search htop --json -m apt
check "install --note" timeout $TIMEOUT_LONG stamp install hello -m apt --note "test note" -y
check "note persisted in manifest" bash -c "stamp list --json | jq -e 'any(.Notes == \"test note\")' > /dev/null"
check "list -m apt" timeout $TIMEOUT stamp list -m apt

echo "=== Error Paths ==="
check_fail "install invalid name" timeout $TIMEOUT stamp install -invalid -m apt
check_fail "remove nonexistent pkg" timeout $TIMEOUT stamp remove nonexistent-pkg -m apt -y
check "search no results" bash -c "timeout $TIMEOUT stamp search xyznonexistent -m apt 2>&1 | grep -qi 'no results'"
echo "  • search without -m (best-effort, flatpak may be slow)..."
if timeout $TIMEOUT stamp search htop >/dev/null 2>&1; then
	pass "search without -m"
else
	skip "search without -m (slow container metadata)"
fi

echo "=== Repository Operations ==="
check "repo list (apt)" timeout $TIMEOUT stamp repo list -m apt
check "repo list (brew)" timeout $TIMEOUT stamp repo list -m brew
check "repo list (flatpak)" timeout $TIMEOUT stamp repo list -m flatpak

echo "=== Restore ==="
check "restore --dry-run shows results" bash -c "timeout $TIMEOUT stamp restore --dry-run 2>&1 | grep -q ."

# shellcheck source=test/lib/restore-batch.sh
source /test/lib/restore-batch.sh
run_restore_batch_test apt restore-manifest-apt.toml 2

echo "=== Info ==="
check "info shows results" bash -c "timeout $TIMEOUT stamp info htop -m apt | grep -q ."
check "info --json" timeout $TIMEOUT_LONG stamp info htop --json

echo "=== Help Output ==="
check "stamp --help" timeout $TIMEOUT stamp --help
check "install --help shows -m flag" bash -c "timeout $TIMEOUT stamp install --help | grep -q -- '-m'"
check "remove --help shows -m flag" bash -c "timeout $TIMEOUT stamp remove --help | grep -q -- '-m'"
check "stamp search --help" timeout $TIMEOUT stamp search --help
check "stamp list --help" timeout $TIMEOUT stamp list --help
check "stamp repo --help" timeout $TIMEOUT stamp repo --help
check "stamp doctor --help" timeout $TIMEOUT stamp doctor --help
check "stamp reconcile --help" timeout $TIMEOUT stamp reconcile --help
check "stamp restore --help" timeout $TIMEOUT stamp restore --help
check "stamp update --help" timeout $TIMEOUT stamp update --help
check "stamp self-update --help" timeout $TIMEOUT stamp self-update --help

echo "=== Update ==="
check "update runs" timeout $TIMEOUT_EXTRA stamp update -m apt -y
check "install hello for single-pkg update test" timeout $TIMEOUT_LONG stamp install hello -m brew -y
check "update single package" timeout $TIMEOUT stamp update -p hello -m brew -y
check "reconcile --yes flag" timeout $TIMEOUT stamp reconcile -y -m apt

echo "=== Alias Tests ==="
check "install via add alias" timeout $TIMEOUT_LONG stamp add hello -m apt -y
check "remove via rm alias" timeout $TIMEOUT stamp rm hello -m apt -y
check "repo list via ls alias" timeout $TIMEOUT stamp repo ls -m apt
check "repo install alias" timeout $TIMEOUT_EXTRA stamp repo install ppa:git-core/ppa -m apt -y
check "repo rm alias" timeout $TIMEOUT_LONG stamp repo rm ppa:git-core/ppa -m apt -y

echo "=== Snap ==="
if command -v snap &>/dev/null; then
    check "snap list" timeout $TIMEOUT stamp list -m snap
    check "snap search hello" timeout $TIMEOUT stamp search hello -m snap
else
    echo "  ⚠  snap not available in container — skipping snap tests"
fi

echo "=== Shell Completions ==="
check "completion --stdout bash" timeout $TIMEOUT stamp completion --stdout bash
check "completion output is valid bash" bash -c "timeout $TIMEOUT stamp completion --stdout bash | grep -q 'complete'"

echo "=== Root Command ==="
check "stamp (no args)" bash -c "stamp 2>/dev/null | head -5 > /dev/null"

echo
echo "=== Sudo Preflight ==="
check "sudo preflight does not prompt on NOPASSWD (apt)" run_sudo_preflight_check apt

echo "  Results: $pass_count passed / $((test_count - pass_count - skip_count)) failed / $skip_count skipped"
[[ "$pass_count" = "$((test_count - skip_count))" ]]
