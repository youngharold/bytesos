#!/bin/sh
# Build the start screen for a device. Needs Go 1.25 or newer, or a folder
# with it in GOROOT. The result is out/start. It carries the time when it was built,
# so that a device can tell which of two is newer: start -built, see door/built.go.
set -eu
cd "$(dirname "$0")/.."
[ -n "${GOROOT:-}" ] && PATH="$GOROOT/bin:$PATH"
export GOTOOLCHAIN=local GOPROXY=off GOMAXPROCS="${CPUS:-3}"
mkdir -p out; cd start
[ -z "$(gofmt -l .)" ] || { echo "not formatted: $(gofmt -l . | tr '\n' ' ')"; exit 1; }
go vet ./... && GOOS=linux GOARCH=arm64 go vet ./...
go test -count=1 ./...
(cd ../view; [ -z "$(gofmt -l .)" ] || { echo "view is not formatted"; exit 1; }; go vet ./... && go test -count=1 ./...)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.built=bytesos-start-built-$(date +%s)." -o ../out/start .
ls -l ../out/start
