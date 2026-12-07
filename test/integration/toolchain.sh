#!/bin/bash
set -eo pipefail

TIMEOUT=10
TIMEOUT_LONG=300
TIMEOUT_EXTRA=600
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

check_listed() {
	desc="$1"
	manager="$2"
	name="$3"
	if out=$(timeout "$TIMEOUT" stamp list -m "$manager" 2>&1) && grep -q "$name" <<<"$out"; then
		pass "$desc"
	else
		fail "$desc"
		# shellcheck disable=SC2001
		echo "$out" | sed 's/^/      | /'
	fi
}

check_not_listed() {
	desc="$1"
	manager="$2"
	name="$3"
	if out=$(timeout "$TIMEOUT" stamp list -m "$manager" 2>&1) && ! grep -q "$name" <<<"$out"; then
		pass "$desc"
	else
		fail "$desc"
		# shellcheck disable=SC2001
		echo "$out" | sed 's/^/      | /'
	fi
}

run_toolchain() {
	manager="$1"
	pkg="$2"
	name="$3"

	echo "=== $manager ==="
	check "install $pkg via $manager" timeout "$TIMEOUT_LONG" stamp install "$pkg" -m "$manager" -y
	check_listed "list shows $pkg" "$manager" "$name"
	check "info $pkg" bash -c \
		"timeout $TIMEOUT_LONG stamp info '$pkg' -m '$manager' | grep -q 'via $manager:'"
	check "update $pkg" timeout "$TIMEOUT_EXTRA" stamp update -p "$pkg" -m "$manager" -y
	check "remove $pkg" timeout "$TIMEOUT_LONG" stamp remove "$pkg" -m "$manager" -y
	check_not_listed "list no longer shows $pkg" "$manager" "$name"
}

echo "=== Integration: Toolchains ==="

stamp --version

check "doctor runs" stamp doctor

run_toolchain go "github.com/rakyll/hey" "rakyll/hey"
run_toolchain cargo "cargo-sort" "cargo-sort"
run_toolchain npm "cowsay" "cowsay"
run_toolchain pipx "pycowsay" "pycowsay"
run_toolchain uv "ruff" "ruff"

echo
echo "  Results: $pass_count passed / $((test_count - pass_count - skip_count)) failed / $skip_count skipped"
[[ "$pass_count" = "$((test_count - skip_count))" ]]
