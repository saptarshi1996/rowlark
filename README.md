<div align="center">

<img src="assets/icon.svg" alt="" width="128" height="128">

# Rowlark

**A fast, small desktop database client for PostgreSQL, MySQL and MariaDB.**

[Features](#features) · [Build it](#build-it) · [Development](#development) · [Roadmap](PLAN.md)

<img src="assets/screenshot.png" alt="Rowlark showing the users table, with the database tree on the left" width="900">

<sub>Shown with the built-in sample data.</sub>

</div>

> **Early development.** There are no releases yet, only macOS on Apple Silicon is supported, and editing data on a server is not finished.

## Features

- **Connections** with TLS, saved on your Mac. Passwords go only into the macOS Keychain.
- **Browsing** by database, schema and object, with quick search (⌘P).
- **Large tables** load in blocks as you scroll. The server does the filtering and sorting.
- **SQL** runs exactly as you typed it, with cancel, server errors, notices and transaction state.
- **Values as stored.** Big integers, decimals, JSON and timestamps are shown as the server wrote them.
- **A prompt before `DROP`, `TRUNCATE`, and `DELETE` or `UPDATE` without `WHERE`.** Permissions stay the database's job.
- **Small.** Go and the system's own web view; no browser is bundled. Always dark.

### Not yet

Saving cell edits, structure and source views, and export. Their screens can be tried on made-up data with `ROWLARK_SAMPLE=1`.

## Build it

You need Go (the version in `go.mod`), Node 22 or newer (to build only; it is not shipped) and the Xcode Command Line Tools (`xcode-select --install`). Full Xcode and an Apple account are not needed.

```sh
git clone https://github.com/saptarshi1996/rowlark.git
cd rowlark
scripts/package-app.sh && open Rowlark.app
```

To look around without a database:

```sh
ROWLARK_SAMPLE=1 Rowlark.app/Contents/MacOS/rowlark
```

## Development

Go for the backend, React and TypeScript for the UI, joined by [Wails](https://wails.io).

```sh
go test ./...                    # Go tests without databases
(cd frontend && npm test)        # UI tests
scripts/gen-bindings.sh          # after changing app/
```

The database tests need Docker or Colima. The test servers use `rowlark` / `rowlark` and the database `rowlark_test`.

```sh
scripts/gen-test-certs.sh
docker compose up -d --wait
ROWLARK_DB_TESTS=1 go test -count=1 ./...
```

See [PLAN.md](PLAN.md) for decisions and the roadmap.

## License

Not yet decided. Until a license is added, all rights are reserved.
