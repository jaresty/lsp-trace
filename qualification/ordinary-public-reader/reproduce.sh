#!/bin/sh
# Darwin, offline module cache required. All generated artifacts live under RUN.
set -eu
umask 077
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
cd "$here/../.."
: "${RUN:?set RUN to a new private evidence directory}" "${GOMODCACHE:?set GOMODCACHE to the offline cache}"
mkdir -m 700 "$RUN" "$RUN/home" "$RUN/tmp"
RUN=$(cd "$RUN" && pwd -P)
telemetry="$RUN/home/Library/Application Support/go/telemetry"
mkdir -p "$telemetry"; printf 'off\n' > "$telemetry/mode"
test "$(stat -f %Lp "$RUN/home")" = 700; test "$(stat -f %Lp "$telemetry/mode")" = 600
go_bin=$(command -v go)
g(){ env -i HOME="$RUN/home" TMPDIR="$RUN/tmp" PATH="$(dirname "$go_bin"):/usr/bin:/bin" GOMODCACHE="$GOMODCACHE" GOCACHE="${GOCACHE:-$RUN/cache}" GOENV=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOWORK=off GOFLAGS='-mod=readonly -buildvcs=false' "$go_bin" "$@"; }
test "$(g env GOVERSION)" = go1.27.4; test "$(g env GOTELEMETRY)" = off; test "$(g env GOOS)" = darwin
cp cmd/lsp-trace/census_owned_inventory.go "$RUN/producer.go"
patch -s "$RUN/producer.go" "$here/producer-overlay.patch"
/usr/bin/python3 - "$RUN" "$here" <<'PY'
import json,pathlib,sys
run,here=map(pathlib.Path,sys.argv[1:]);root=pathlib.Path.cwd()
overlay={str(root/'cmd/lsp-trace/census_owned_inventory.go'):str(run/'producer.go')}
fixture=here/'controlled_ordinary_argv_fixture.go.txt'
assert fixture.is_file() and not (root/'sessionruntime/controlled_ordinary_argv_fixture.go').exists()
overlay[str(root/'sessionruntime/controlled_ordinary_argv_fixture.go')]=str(fixture)
(run/'overlay.json').write_text(json.dumps({'Replace':overlay}))
PY
g build -overlay="$RUN/overlay.json" -tags=lsp_trace_controlled_describe_fixture -o "$RUN/producer" ./cmd/lsp-trace
g build -o "$RUN/reader" ./cmd/lsp-trace
cp "$here/accept.py" "$RUN/accept.py"
exec /usr/bin/python3 "$RUN/accept.py"
