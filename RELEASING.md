# Releasing

Goflow and `adapters/zog` are two modules in one repository, and each has its own tags. Both can be tagged at the same commit, because the adapter's `go.mod` already names the version of Goflow that is about to be released. Its `replace` directive only has an effect inside this repository.

1. In a pull request:
   - Give the version and date in `CHANGELOG.md`.
   - Set the version of `github.com/RajaARK99/goflow` in the `go.mod` of `adapters/zog`, `examples`, `benchmarks`, and `conformance`, and that of the adapter in `examples`.
   - Run the checks below.
2. After the merge, tag the merge commit:

   ```sh
   git checkout main && git pull
   git tag -a v0.1.0 -m "Goflow v0.1.0"
   git tag -a adapters/zog/v0.1.0 -m "Goflow zog adapter v0.1.0"
   git push origin v0.1.0 adapters/zog/v0.1.0
   gh release create v0.1.0 --title "Goflow v0.1.0" --notes-file CHANGELOG.md
   ```

A published version cannot be changed: Go's module mirror keeps it, even if the tag is deleted or moved. To take one back, release a new version with a `retract` directive.

## Checks

```sh
gofmt -l .
for m in . adapters/zog conformance examples benchmarks; do
	(cd $m && go vet ./... && go test ./... && go run honnef.co/go/tools/cmd/staticcheck@latest ./...)
done
go test -race ./...
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

Run each fuzz target for ten minutes, for example `go test ./z -run '^$' -fuzz '^FuzzSyntax$' -fuzztime 10m -fuzzminimizetime 20x`. Without the last option, Go can spend most of the time on shortening its samples. The targets are `FuzzTreeAgainstReference` and `FuzzNormalize` in `internal/route`, and `FuzzParse`, `FuzzText`, `FuzzSyntax`, and `FuzzEmail` in `z`.

Open the pages in `examples/docsui` in a browser and look at them.

## A private repository

As long as the repository is private, only people with access can install the modules, and they have to tell Go not to use the public mirror:

```sh
go env -w GOPRIVATE=github.com/RajaARK99/*
```
