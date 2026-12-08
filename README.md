# Rowlark

A fast, small desktop database client for **PostgreSQL** and **MySQL/MariaDB**.

> **Status: early development.** The app saves connections (passwords in the macOS Keychain), connects, lists what is in your databases, shows the rows of tables and views, which the server filters and sorts, and runs your SQL. Structure and editing do not work against a server yet; start it with `ROWLARK_SAMPLE=1` to try those screens on made-up data.

## Tech stack

Go, with a TypeScript and React UI drawn by the system's own web view through [Wails](https://wails.io). No browser is bundled. Always dark.

## Development

You need Go (the version in `go.mod`), Node 22 or newer (to build only; it is not shipped) and, on macOS, the Xcode Command Line Tools (`xcode-select --install`). Full Xcode and an Apple account are not needed. Docker or Colima is only needed for database tests.

```sh
scripts/package-app.sh && open Rowlark.app   # build and run the app
ROWLARK_SAMPLE=1 Rowlark.app/Contents/MacOS/rowlark   # the same, on made-up data
go test ./...                                # Go tests without databases
(cd frontend && npm test)                    # UI tests
scripts/gen-bindings.sh                      # after changing app/
```

With the test databases (user, password and database are `rowlark` / `rowlark` / `rowlark_test`):

```sh
scripts/gen-test-certs.sh
docker compose up -d --wait
ROWLARK_DB_TESTS=1 go test -count=1 ./...
```

See [PLAN.md](PLAN.md) for decisions and the roadmap.

## License

Not yet decided. Until a license is added, all rights are reserved.
