# Rowlark

A fast, small desktop database client for **PostgreSQL** and **MySQL/MariaDB**.

> **Status: early development.** The database drivers work and are tested. The UI exists but still runs on sample data: it does not connect to a database yet.

## Tech stack

Go, with a native [Fyne](https://fyne.io) UI. No webview, no JavaScript. Always dark.

## Development

You need Go (the version in `go.mod`) and, on macOS, the Xcode Command Line Tools (`xcode-select --install`). Full Xcode and an Apple account are not needed. Docker or Colima is only needed for database tests.

```sh
go run .                    # run the app
scripts/package-app.sh      # build Rowlark.app
go test ./...               # tests without databases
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
