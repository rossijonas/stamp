#!/bin/sh
set -eu

usage() {
  echo "usage: $0 <binary-path>" >&2
  exit 2
}

if [ "$#" -ne 1 ]; then
  usage
fi

artifact=$1
if [ ! -f "$artifact" ]; then
  echo "error: artifact not found: $artifact" >&2
  exit 1
fi

if ! command -v go >/dev/null 2>&1; then
  echo "error: go is required to inspect build metadata" >&2
  exit 1
fi

if ! info=$(go version -m "$artifact" 2>&1); then
  echo "error: failed to read Go build metadata from $artifact" >&2
  printf '%s\n' "$info" >&2
  exit 1
fi

if ! printf '%s\n' "$info" | awk '$1 == "build" && $2 == "CGO_ENABLED=0" { found = 1 } END { exit !found }'; then
  echo "error: $artifact was not built with CGO_ENABLED=0" >&2
  printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^CGO_ENABLED=/' >&2
  exit 1
fi

goos=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^GOOS=/ { sub(/^GOOS=/, "", $2); print $2; exit }')
goarch=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^GOARCH=/ { sub(/^GOARCH=/, "", $2); print $2; exit }')

if [ -z "$goos" ] || [ -z "$goarch" ]; then
  echo "error: could not determine GOOS/GOARCH from $artifact" >&2
  exit 1
fi

if [ "$goos/$goarch" != "linux/amd64" ]; then
  exit 0
fi

goamd64=$(printf '%s\n' "$info" | awk '$1 == "build" && $2 ~ /^GOAMD64=/ { sub(/^GOAMD64=/, "", $2); print $2; exit }')
if [ "$goamd64" != "v1" ]; then
  echo "error: $artifact requires GOAMD64=v1 for linux/amd64 (got: ${goamd64:-unset})" >&2
  exit 1
fi

if ! command -v file >/dev/null 2>&1; then
  echo "error: file is required to verify static linking" >&2
  exit 1
fi

if ! file "$artifact" | grep -q 'statically linked'; then
  echo "error: $artifact is not statically linked" >&2
  file "$artifact" >&2
  exit 1
fi

objdump_cmd=${OBJDUMP:-objdump}
if ! command -v "$objdump_cmd" >/dev/null 2>&1; then
  echo "error: GNU objdump is required to verify absence of unguarded AVX instructions (set OBJDUMP=gobjdump on macOS)" >&2
  exit 1
fi

# Go's standard library includes AVX2/AVX-512 assembly guarded by runtime CPU
# feature checks when GOAMD64=v1. Those instructions are safe on non-AVX CPUs.
# Reject AVX instructions outside the Go toolchain source tree or in cgo wrappers.
goroot=$(go env GOROOT)
if [ -z "$goroot" ]; then
  echo "error: could not determine GOROOT" >&2
  exit 1
fi

if ! disassembly=$("$objdump_cmd" -d "$artifact"); then
  echo "error: failed to disassemble $artifact with $objdump_cmd" >&2
  exit 1
fi

avx_addresses=$(printf '%s\n' "$disassembly" | awk '
  {
    for (i = 1; i <= NF; i++) {
      mnemonic = $i
      if (mnemonic ~ /^v[a-z][a-z0-9]*$/ && mnemonic != "verr" && mnemonic != "verw") {
        address = $1
        sub(/:$/, "", address)
        print address
        next
      }
    }
  }
')
if [ -n "$avx_addresses" ]; then
  if ! mapped=$(printf '%s\n' "$avx_addresses" | go tool addr2line "$artifact"); then
    echo "error: failed to resolve AVX instruction addresses in $artifact" >&2
    exit 1
  fi
  offenders=$(printf '%s\n' "$mapped" | awk -v srcprefix="$goroot/src/" '
    NR % 2 == 1 { fn = $0; next }
    {
      src = $0
      if (index(src, srcprefix) != 1 || fn ~ /(_cgo|_Cfunc|^x_cgo|crosscall)/) {
        print fn " (" src ")"
      }
    }
  ')
  if [ -n "$offenders" ]; then
    echo "error: $artifact contains AVX instructions outside Go runtime-guarded code" >&2
    printf '%s\n' "$offenders" | head -5 >&2
    exit 1
  fi
fi

echo "ok: $artifact uses CGO_ENABLED=0 and GOAMD64=v1 and is a static linux/amd64 binary; AVX is limited to Go runtime-guarded paths"
