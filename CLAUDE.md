# Rowlark

Fast, small, open-source desktop DB client (PostgreSQL, MySQL/MariaDB). 100% Go: native UI with Fyne, no webview, no JavaScript. Plan and decisions are in `PLAN.md`; read it before making architectural choices.

## About the owner

Knows JavaScript/TypeScript and Go. Prefer boring, readable code, and comment the *why*.

## Layout

- `db/`: drivers, `Value`, streaming, introspection. No UI imports.
- `model/`: staged edits, SQL generation, and the sample data the UI still runs on.
- `ui/`: Fyne UI. The data grid is our own (`ui/grid.go`); do not use `widget.Table`, which breaks at large row counts.
- `main.go`: starts the app.
- `docker-compose.yml`: Postgres 14–17, MySQL 8/9, MariaDB test servers.

## Rules

- **Type fidelity:** values stay the server's text; never go through float64 or reformat decimals, big ints, JSON or timestamps. Unknown types are `Unknown` with their text. Edits send text with an explicit server-side cast.
- **Large results:** stream in ~1k-row batches; never wrap or rewrite the user's SQL in LIMIT/OFFSET; the grid keeps a bounded window; exports run straight from the driver to the file; truncate large cells.
- **Drivers:** the UI only talks to the `db.Driver` interface and normalized types. Dialect and flavor quirks stay inside drivers. No plugin system.
- **Secrets:** passwords only in the OS keychain, never in config files, logs or a local database.
- **Untrusted data:** DB values, errors and schema names are plain text everywhere; never execute or interpret them. See PLAN.md.
- **Permissions and safety:** the database enforces permissions. Never parse SQL to allow or block it. No read-only mode. The one guard is a Confirm | Cancel prompt before DROP, TRUNCATE and DELETE/UPDATE without WHERE; it never blocks.
- **No environment color tags** anywhere.
- **Platforms:** macOS on Apple Silicon first; nothing macOS-only without a build tag. Building must not require Xcode or an Apple account (Command Line Tools only).
- **Theme:** dark only, permanently. All colors come from `ui/theme.go`.
- **License:** intentionally none for now. Don't add a LICENSE file.
- **Tests:** every feature and bug fix ships with tests. CI fails below 95% statement coverage. Fix bugs test-first. New drivers or types need golden tests.

## Commands

- Run: `go run .`
- Package: `scripts/package-app.sh` (makes `Rowlark.app`)
- Unit tests: `go test ./...` (database tests are skipped)
- All tests: `scripts/gen-test-certs.sh && docker compose up -d --wait`, then `ROWLARK_DB_TESTS=1 go test -count=1 -coverprofile=coverage.out ./db ./model ./ui`
- Coverage total: `go tool cover -func=coverage.out | tail -1`
- Format/lint: `gofmt -w .` / `go vet ./...`

## Conventions

- `gofmt` and `go vet` clean; handle errors, no `panic` in non-test code.
- Small, focused commits. Do not commit unless asked.
- Don't add dependencies without a reason.
