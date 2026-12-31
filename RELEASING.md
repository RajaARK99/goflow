# Releasing

Goflow and the directories in `adapters` are separate modules in one repository, and each has its own tags. All can be tagged at the same commit, because the `go.mod` of an adapter already names the version of Goflow that is about to be released. Its `replace` directive only has an effect inside this repository.

1. In a pull request:
   - Give the version and date in `CHANGELOG.md`.
   - Set the version of `github.com/RajaARK99/goflow` in the `go.mod` of all other modules, and those of the adapters in `examples`.
   - Run the checks below.
2. After the merge, tag the merge commit. For example, for `v0.1.0-rc.1`:

   ```sh
   git checkout main && git pull
   v=v0.1.0-rc.1
   tags="$v"
   for a in jwt otel websocket zog; do tags="$tags adapters/$a/$v"; done
   for t in $tags; do git tag -a "$t" -m "$t"; done
   git push origin $tags
   gh release create "$v" --title "Goflow $v" --notes-file CHANGELOG.md --prerelease # not for final versions
   ```

A published version cannot be changed: Go's module mirror keeps it, even if the tag is deleted or moved. To take one back, release a new version with a `retract` directive.

`go get github.com/RajaARK99/goflow` prefers final versions. As long as there is none, it installs the newest release candidate.

## Checks

```sh
gofmt -l .
for m in . adapters/* conformance examples benchmarks; do
	(cd $m && go vet ./... && go test ./... && go run honnef.co/go/tools/cmd/staticcheck@latest ./...)
done
go test -race ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

Run each fuzz target for ten minutes, for example `go test ./z -run '^$' -fuzz '^FuzzSyntax$' -fuzztime 10m -fuzzminimizetime 20x`. Without the last option, Go can spend most of the time on shortening its samples. The targets are `FuzzTreeAgainstReference` and `FuzzNormalize` in `internal/route`, `FuzzForm` in the root, and `FuzzParse`, `FuzzText`, `FuzzSyntax`, `FuzzEmail`, `FuzzUnion`, and `FuzzTag` in `z`.

Before a final version, run both tests of `benchmarks/cmd/soak` in Linux, which take about an hour.

Open the pages in `examples/docsui` and `examples/live` in a browser and look at them.

## A private repository

As long as the repository is private, only people with access can install the modules, and they have to tell Go not to use the public mirror:

```sh
go env -w GOPRIVATE=github.com/RajaARK99/*
```
