#!/bin/bash
# Build and test both halves: the helper for Windows and the phone's side.
# Everything lands in out/helper. The three parts do not need each other, so
# they run at the same time, each on one processor.
set -eu
cd "$(dirname "$0")"
go=${GOROOT:+$GOROOT/bin/}go; out=$PWD/../out/helper; logs=$(mktemp -d)
trap 'rm -rf "$logs"' EXIT
version=$(cat VERSION)
export CGO_ENABLED=0 GOMAXPROCS=1 GOFLAGS=${GOFLAGS:--p=1}
mkdir -p "$out"
[ -z "$("${go}fmt" -l .)" ] || { echo "gofmt is not happy"; exit 1; }

helper() { "$go" vet ./... && "$go" test ./... && "$go" build -trimpath -o "$out/pretend" .; } # pretend: the helper on a recorded computer, for this machine
phone() { cd phone && "$go" vet ./... && "$go" test ./... && GOOS=linux GOARCH=arm64 "$go" build -trimpath -ldflags "-s -w" -o "$out/phone" ./try; }
windows() {
    "$go" build -o "$logs/dress" ./dress
    for a in amd64 arm64; do
        GOOS=windows GOARCH=$a "$go" vet .
        GOOS=windows GOARCH=$a "$go" build -trimpath -ldflags "-s -w" -o "$logs/helper-$a.exe" .
        "$logs/dress" "$logs/helper-$a.exe" "$version"
        mv "$logs/helper-$a.exe" "$out/"
    done
}
bad=0; jobs=()
for part in helper phone windows; do
    (set -e; $part) >"$logs/$part" 2>&1 & jobs+=($!)
done
for j in "${jobs[@]}"; do wait "$j" || bad=1; done
cat "$logs/helper" "$logs/phone" "$logs/windows"
[ $bad = 0 ] || { echo "NOT BUILT"; exit 1; }
sum=(shasum -a 256); command -v sha256sum >/dev/null && sum=(sha256sum)
(cd "$out" && "${sum[@]}" helper-*.exe phone >SHA256SUMS)
ls -l "$out"
