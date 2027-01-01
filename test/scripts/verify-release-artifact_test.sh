#!/bin/sh
set -eu

script_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH='' cd -- "$script_dir/../.." && pwd)
verifier="$repo_root/scripts/verify-release-artifact.sh"

tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/stamp-release-verifier.XXXXXX")
cleanup() {
  rm -rf "$tmp_dir"
}
trap cleanup EXIT HUP INT TERM

output_file="$tmp_dir/output.txt"

expect_pass() {
  binary=$1
  if ! "$verifier" "$binary" >"$output_file" 2>&1; then
    cat "$output_file" >&2
    echo "FAIL: expected verifier to accept $binary" >&2
    exit 1
  fi
}

expect_fail() {
  binary=$1
  pattern=$2
  if "$verifier" "$binary" >"$output_file" 2>&1; then
    cat "$output_file" >&2
    echo "FAIL: expected verifier to reject $binary" >&2
    exit 1
  fi
  if ! grep -q "$pattern" "$output_file"; then
    cat "$output_file" >&2
    echo "FAIL: expected rejection message to contain: $pattern" >&2
    exit 1
  fi
}

cd "$repo_root"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -ldflags='-s -w' -o "$tmp_dir/stamp-v1" ./cmd/stamp
expect_pass "$tmp_dir/stamp-v1"
echo "ok: accepts CGO_ENABLED=0 GOAMD64=v1 linux/amd64 binary"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v3 go build -ldflags='-s -w' -o "$tmp_dir/stamp-v3" ./cmd/stamp
expect_fail "$tmp_dir/stamp-v3" "GOAMD64=v1"
echo "ok: rejects GOAMD64=v3 binary"

expect_fail "$tmp_dir/missing-binary" "artifact not found"
echo "ok: rejects missing artifact"

cc=$(go env CC 2>/dev/null || true)
cc_cmd=${cc%% *}
if [ "$(uname -s)" = "Linux" ] && [ -n "$cc_cmd" ] && command -v "$cc_cmd" >/dev/null 2>&1; then
  if ! CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -ldflags='-s -w' -o "$tmp_dir/stamp-cgo" ./cmd/stamp >"$tmp_dir/cgo-build.log" 2>&1; then
    cat "$tmp_dir/cgo-build.log" >&2
    echo "FAIL: failed to build cgo-enabled linux/amd64 fixture" >&2
    exit 1
  fi
  expect_fail "$tmp_dir/stamp-cgo" "CGO_ENABLED=0"
  echo "ok: rejects cgo-enabled binary"
else
  echo "skip: cgo-enabled linux/amd64 fixture unavailable on this host"
fi

fake_objdump="$tmp_dir/fakebin/objdump"
mkdir "$tmp_dir/fakebin"
cat >"$fake_objdump" <<'EOF'
#!/bin/sh
exit 1
EOF
chmod +x "$fake_objdump"
if OBJDUMP="$fake_objdump" "$verifier" "$tmp_dir/stamp-v1" >"$output_file" 2>&1; then
  cat "$output_file" >&2
  echo "FAIL: expected objdump failure to fail verification" >&2
  exit 1
fi
if ! grep -q "failed to disassemble" "$output_file"; then
  cat "$output_file" >&2
  echo "FAIL: expected objdump failure message" >&2
  exit 1
fi
echo "ok: rejects objdump failures"

mkdir -p "$tmp_dir/avxfixture"
cat >"$tmp_dir/avxfixture/go.mod" <<'EOF'
module avxfixture

go 1.26
EOF
cat >"$tmp_dir/avxfixture/main.go" <<'EOF'
package main

func avx()

func main() {
	avx()
}
EOF
cat >"$tmp_dir/avxfixture/avx_amd64.s" <<'EOF'
#include "textflag.h"

TEXT ·avx(SB), NOSPLIT, $0-0
	VPOR Y0, Y1, Y2
	RET
EOF
(
  cd "$tmp_dir/avxfixture"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -ldflags='-s -w' -o "$tmp_dir/stamp-avx" .
)
expect_fail "$tmp_dir/stamp-avx" "AVX instructions outside Go runtime-guarded code"
echo "ok: rejects unguarded AVX instructions"

echo "all release verifier tests passed"
