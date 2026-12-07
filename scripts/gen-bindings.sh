#!/bin/sh
# Writes the TypeScript types and calls for the Go service. Run it after changing
# anything exported in app/; CI fails if the result differs from what is committed.
set -eu
cd "$(dirname "$0")/.."
version=$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)
go run "github.com/wailsapp/wails/v3/cmd/wails3@$version" generate bindings -ts -i -d frontend/bindings
