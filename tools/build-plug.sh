#!/bin/bash
# Build the drive that starts BytesOS on a computer: out/plug.img. It starts the
# old way (BIOS), the new way (UEFI) and with Secure Boot on.
set -eu
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=local GOPROXY=off
img=${PLUG_BUILDER:-bytesos-plug:1}; go=${GOROOT:+$GOROOT/bin/}go
docker image inspect "$img" >/dev/null 2>&1 || docker build -t "$img" - <tools/plug.Dockerfile
mkdir -p out build/plug
(cd plug && "$go" vet ./... && "$go" test ./... && GOOS=linux GOARCH=amd64 "$go" vet ./... &&
    GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -trimpath -ldflags "-s -w -X main.madeOn=$(date -u +%F)" -o ../build/plug/init .)
# The start screen of a computer, see start/pc.go
(cd start && "$go" vet ./... && "$go" test ./... && GOOS=linux GOARCH=amd64 "$go" vet ./... &&
    GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -trimpath -ldflags "-s -w" -o ../build/plug/start .)
for m in door drivers energy wifi ai cable internet outside view windows; do (cd $m && "$go" vet ./... && GOOS=linux GOARCH=amd64 "$go" vet ./... && "$go" test ./...); done
(cd home && "$go" vet ./... && "$go" build -trimpath -ldflags "-s -w" -o ../out/reach . &&
    GOOS=linux GOARCH="${BUILDER_ARCH:-$("$go" env GOARCH)}" CGO_ENABLED=0 "$go" build -trimpath -o ../build/plug/reach .)
TRY=1 OUT="$PWD/build/plug/first-try" kernel/computer/build.sh
docker run --rm --network none --cpus "${CPUS:-2}" -v "$PWD:/w" "$img" bash /w/tools/make-plug.sh
# The tests that need Linux, and the drive that was just made
(cd plug && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" test -c -o ../build/plug/plug.test .)
docker run --rm --network none --cpus "${CPUS:-2}" -e PLUG_IMAGE=/w/out/plug.img -v "$PWD:/w:ro" -w /w/plug "$img" /w/build/plug/plug.test
GO="$go" tools/drivers-test.sh
ls -l out/plug.img
