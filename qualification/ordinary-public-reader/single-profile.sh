#!/bin/sh
set -eu
umask 077
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
cd "$here/../.."
: "${RUN:?new evidence path}" "${GOMODCACHE:?offline cache}"
mkdir -m 700 "$RUN" "$RUN/home" "$RUN/tmp"
RUN=$(cd "$RUN" && pwd -P)
telemetry="$RUN/home/Library/Application Support/go/telemetry"
mkdir -p "$telemetry"; printf 'off\n' > "$telemetry/mode"
test "$(stat -f %Lp "$RUN/home")" = 700; test "$(stat -f %Lp "$telemetry/mode")" = 600
go_bin=$(command -v go)
g(){ env -i HOME="$RUN/home" TMPDIR="$RUN/tmp" PATH="$(dirname "$go_bin"):/usr/bin:/bin" GOMODCACHE="$GOMODCACHE" GOCACHE="${GOCACHE:-$RUN/cache}" GOENV=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOWORK=off GOFLAGS='-mod=readonly -buildvcs=false' "$go_bin" "$@"; }
test "$(g env GOVERSION)" = go1.27.4; test "$(g env GOTELEMETRY)" = off; test "$(g env GOOS)" = darwin
if [ "${1-}" = --reviewed-v3 ]; then
  g build -tags=lsp_trace_retained_stage -o "$RUN/reader" ./cmd/lsp-trace
else
  g build -o "$RUN/reader" ./cmd/lsp-trace
fi
case "${1-}" in
  --reviewed-v3) set -- SingleProfile.test_mixed_reviewed_v3 ;;
  '') set -- ;;
  *) exit 2 ;;
esac
exec env -i RUN="$RUN" HOME="$RUN/home" TMPDIR="$RUN/tmp" PATH=/usr/bin:/bin /usr/bin/python3 -B "$here/test_single_profile.py" "$@"
