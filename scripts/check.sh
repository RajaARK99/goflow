#!/usr/bin/env bash
# Runs all checks of all modules at the same time. In Git Bash it also works on
# Windows.
#
#   scripts/check.sh          # format, vet, tests, staticcheck, vulnerabilities
#   scripts/check.sh --race   # and the race detector, which needs a C compiler
set -u
cd "$(dirname "$0")/.."
root=$PWD
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
staticcheck=honnef.co/go/tools/cmd/staticcheck@latest
govulncheck=golang.org/x/vuln/cmd/govulncheck@latest

# run <name> <directory> <command...> keeps the output for later.
run() {
	name=$1 dir=$2
	shift 2
	(cd "$root/$dir" && if "$@" >"$out/$name.log" 2>&1; then echo ok; else echo FAILED; fi >"$out/$name.result") &
}
formatted() { files=$(gofmt -l .) && [ -z "$files" ] || { echo "not formatted: $files"; return 1; }; }
module() { go vet ./... && go test ./... && go run "$staticcheck" ./...; }

run format . formatted
run vulnerabilities . go run "$govulncheck" ./...
for dir in . adapters/* conformance examples examples/todo benchmarks; do
	run "module-$(echo "$dir" | tr / -)" "$dir" module
done
wait
if [ "${1:-}" = --race ]; then # on its own, because it needs all processors
	run race . go test -race ./...
	wait
fi

failed=0
for result in "$out"/*.result; do
	name=$(basename "$result" .result)
	printf '%-28s %s\n' "$name" "$(cat "$result")"
	if grep -q FAILED "$result"; then
		failed=1
		grep -v "no test files" "$out/$name.log" | tail -n 40
	fi
done
exit $failed
