#!/bin/bash
# The tests of the helper as a program for Windows, in Wine. Those called
# TestReal ask the real Windows interface. Needs Docker and an image with Wine
# (WINE_IMAGE). For amd64: WINE_IMAGE=image ARCH=amd64 ./wine-test.sh TestReal,
# and GODEBUG as in cable-test.sh.
set -eu
cd "$(dirname "$0")"
go=${GOROOT:+$GOROOT/bin/}go; out=$(mktemp -d "$PWD/../out/wine.XXXX"); trap 'rm -rf "$out"' EXIT
GOOS=windows GOARCH=${ARCH:-arm64} CGO_ENABLED=0 "$go" test -c -o "$out/test.exe" .
# Wine makes windows only with a screen driver; "null" is one that draws nothing.
# It counts from the next start of Wine, so the first one has to end before.
docker run --rm --cpus 2 -e T="${1:-.}" ${GODEBUG:+-e GODEBUG="$GODEBUG"} -v "$out:/h:ro" -v "$PWD/testdata:/t/testdata:ro" -w /t "${WINE_IMAGE:-bytesos-wine:1}" sh -c '
    wine reg add "HKCU\Software\Wine\Drivers" /v Graphics /d null /f >/dev/null 2>&1; wineserver -w
    timeout 55 wine /h/test.exe -test.v -test.run "$T" 2>&1' | tr -d '\r' >"$out/log" || true
grep -E '^ *--- (FAIL|SKIP)|^panic' "$out/log" || true
echo "$(grep -c '^--- PASS' "$out/log") good, all in all: $(tail -1 "$out/log")"
[ "$(tail -1 "$out/log")" = PASS ]
