<div align="center">

<img src="assets/icon.svg" alt="" width="128" height="128">

# Rowlark

**A fast, small desktop database client.**

[Features](#features) · [Build it](#build-it) · [Development](#development) · [Roadmap](PLAN.md)

<img src="assets/screenshot.png" alt="Rowlark showing the users table, with the database tree on the left" width="900">

<sub>Shown with the built-in sample data.</sub>

</div>

> **Early development.** There are no releases yet, and only macOS on Apple Silicon is supported.

## Features

- **Databases.** PostgreSQL, MySQL and MariaDB today. More will be added.
- **Connections** with TLS, saved on your Mac. Passwords go only into the macOS Keychain.
- **Browsing** by database, schema and object, with quick search (⌘P).
- **Large tables** load in blocks as you scroll. The server does the filtering; to sort, write `ORDER BY` in the SQL tab.
- **Editing cells.** Change values in the grid, review the exact SQL, then commit everything in one transaction. Rows are found by their primary key, and if the server refuses any change, nothing is saved. Tables without a primary key are read-only. There is no UI for adding or deleting rows, or for changing structure: use the SQL tab.
- **Filter bar** with a `WHERE` condition, or right-click a cell to filter by its value.
- **Keyboard:** arrows, Enter or F2 to edit, Tab to move on, Space to read a whole value, ⌘Z to undo an edit, ⌘S to commit.
- **Structure and source.** Columns, indexes, constraints, foreign keys and triggers, and the definitions of views, functions, sequences and types.
- **SQL** with highlighting, run exactly as you typed it, with cancel, server errors, warnings and notices, and transaction state.
- **Values as stored.** Big integers, decimals, JSON and timestamps are shown as the server wrote them.
- **A prompt before `DROP`, `TRUNCATE`, and `DELETE` or `UPDATE` without `WHERE`.** Permissions stay the database's job.
- **Small.** Go and the system's own web view; no browser is bundled. Always dark.

### Footprint

| | |
|---|---|
| Download (`.dmg`) | 6 MB |
| Installed | 15 MB |
| Memory, just opened | about 90 MB |

Version 0.1.0 on an Apple M1 with macOS 27.2, measured with `scripts/measure.sh`. The memory figure includes the web view's own processes. It is for the app at rest: it grows as you open tables and run queries.

### Not yet

Export.

## Build it

You need Go (the version in `go.mod`), Node 22 or newer (to build only; it is not shipped) and the Xcode Command Line Tools (`xcode-select --install`). Full Xcode and an Apple account are not needed.

```sh
git clone https://github.com/saptarshi1996/rowlark.git
cd rowlark
scripts/package-app.sh && open Rowlark.app
```

To make a disk image for someone else to install:

```sh
scripts/make-dmg.sh
```

It is not signed with an Apple developer certificate, so the first time they open it they have to allow it in **System Settings → Privacy & Security → Open Anyway**.

To look around without a database:

```sh
ROWLARK_SAMPLE=1 Rowlark.app/Contents/MacOS/rowlark
```

## Development

Go for the backend, React and TypeScript for the UI, joined by [Wails](https://wails.io).

```sh
go test ./...                    # Go tests without databases
(cd client && npm test)        # UI tests
scripts/gen-bindings.sh          # after changing app/
```

The database tests need Docker or Colima. The test servers use `rowlark` / `rowlark` and the database `rowlark_test`. `scripts/seed-test-data.sh` adds sample tables to the MySQL and MariaDB ones to try the app on.

```sh
scripts/gen-test-certs.sh
docker compose up -d --wait
ROWLARK_DB_TESTS=1 go test -count=1 ./...
```

See [PLAN.md](PLAN.md) for decisions and the roadmap.

## License

Not yet decided. Until a license is added, all rights are reserved.
