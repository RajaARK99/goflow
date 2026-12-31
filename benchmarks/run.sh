#!/bin/sh
# Runs all benchmarks and writes the results to results/<name>. The rounds
# alternate between the contestants, so that a computer that gets slower as it
# warms up slows all of them down.
#
#   ./run.sh <name> [rounds] [benchtime] [flags of cmd/load...]
set -eu
cd "$(dirname "$0")"
name=${1:?usage: run.sh <name> [rounds] [benchtime]}
rounds=${2:-10}
benchtime=${3:-500ms}
[ $# -gt 3 ] && shift 3 || shift $#
out=results/$name
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
mkdir -p "$out"

go test -c -o "$bin/bench.exe" .
go build -o "$bin/server.exe" ./cmd/server
go build -o "$bin/load.exe" ./cmd/load

{
	echo "commit:     $(git rev-parse HEAD)$(git diff --quiet HEAD -- .. ':!results' || echo ' with changes')"
	echo "go:         $(go version)"
	echo "experiment: $(go env GOEXPERIMENT)"
	echo "GOMAXPROCS: ${GOMAXPROCS:-default}, GOGC: ${GOGC:-default}"
	echo "system:     $(uname -srm)"
	echo "rounds:     $rounds, benchtime: $benchtime, load: ${*:-defaults}"
	go list -m github.com/gofiber/fiber/v3 github.com/labstack/echo/v5 github.com/go-chi/chi/v5 github.com/uptrace/bunrouter github.com/valyala/fasthttp
} >"$out/environment.txt"

: >"$out/go-bench.txt"
i=0
while [ "$i" -lt "$rounds" ]; do
	"$bin/bench.exe" -test.run '^$' -test.bench . -test.benchtime "$benchtime" >>"$out/go-bench.txt"
	i=$((i + 1))
done
"$bin/load.exe" -server "$bin/server.exe" "$@" >"$out/end-to-end.txt"
