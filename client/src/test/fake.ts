// A small stand-in for the Go service, enough to drive every screen.
import { vi } from "vitest";
import type { Api, Column, Connection, Database, Page, Query, Ref, Result, Row, System } from "../types";

export const LONG = "acme-corporation-eu-central-1-production-read-replica-for-finance-reporting";
export const NASTY = '<img src=x onerror="window.hacked=1">';

const column = (name: string, nullable = false, numeric = false): Column => ({ name, type: numeric ? "bigint" : "text", nullable, key: name === "id", numeric, chars: 10 });
export const columns = [column("id", false, true), column("name", true), column("plan")];

const folder = (kind: string, ...names: string[]) => ({ kind, objects: names.map((name) => ({ name, estimate: kind === "Tables" ? "200" : "" })) });

const tree = (): Database[] => [
  {
    name: "rowlark_test", loaded: true,
    schemas: [
      { name: "public", folders: [folder("Tables", "users", "orders"), folder("Views", "active_users"), folder("Functions", "total"), folder("Sequences", "users_id_seq")] },
      { name: "billing", folders: [folder("Tables", "refunds")] },
    ],
  },
  { name: "postgres", loaded: true, schemas: [{ name: "public", folders: [] }] },
];

export function fake(rows = 5) {
  let connections: Connection[] = [
    { name: "local-postgres", engine: "PostgreSQL", address: "rowlark@127.0.0.1:5432", server: "PostgreSQL 16.4" },
    { name: "local-mysql8", engine: "MySQL", address: "root@127.0.0.1:33080", server: "MySQL 8.4" },
    { name: LONG, engine: "MariaDB", address: "app@db.example.com:3306", server: "MariaDB" },
  ];
  let recent = ["local-postgres", "local-mysql8"];
  const data = Array.from({ length: rows }, (_, i): Row => ({
    id: i,
    cells: [String(i + 1), i === 1 ? "" : i === 2 ? NASTY : `person ${i}`, "pro"].map((text, c) => ({ text, null: i === 1 && c === 1, edited: false, was: "", wasNull: false })),
  }));
  const results = new Map<number, Row[]>();
  let runs = 0;
  const edits = new Map<string, { text: string; null: boolean }>();
  const pageOf = (list: Row[], offset = 0, limit = list.length, cols = columns): Page => ({
    columns: cols, matched: list.length, total: rows, unsaved: edits.size, problem: "", editable: true, readOnly: "",
    rows: list.slice(offset, offset + limit).map((r) => ({
      id: r.id,
      cells: r.cells.map((c, i) => {
        const e = edits.get(`${r.id}.${i}`);
        return e ? { ...e, edited: true, was: c.text, wasNull: c.null } : c;
      }),
    })),
  });
  const text = (names: string[], ...values: string[][]): Page => ({
    columns: names.map((n) => column(n)), matched: values.length, total: values.length, unsaved: 0, problem: "", editable: false, readOnly: "",
    rows: values.map((v, id) => ({ id, cells: v.map((t) => ({ text: t, null: false, edited: false, was: "", wasNull: false })) })),
  });
  const find = (name: string) => {
    const c = connections.find((x) => x.name === name);
    if (!c) throw new Error("that connection no longer exists");
    return c;
  };

  const api = {
    Home: vi.fn(async () => ({
      problem: "", version: "0.1.0", repository: "https://example.com/rowlark", connections: [...connections],
      recent: recent.map((name) => ({ name, when: "Just now" })),
    })),
    Open: vi.fn(async (name: string) => {
      const connection = find(name);
      recent = [name, ...recent.filter((n) => n !== name)];
      return { connection, databases: tree() };
    }),
    Delete: vi.fn(async (name: string) => {
      connections = connections.filter((c) => c.name !== name);
      recent = recent.filter((n) => n !== name);
    }),
    Database: vi.fn(async (_conn: string, name: string): Promise<Database> => ({ name, loaded: true, schemas: [] })),
    Disconnect: vi.fn(async (_name: string) => edits.clear()),
    Unsaved: vi.fn(async (_name: string) => edits.size),
    Form: vi.fn(async (name: string) => {
      const c = find(name);
      return { engine: c.engine, name, host: "127.0.0.1", port: "5432", user: "rowlark", password: "", database: "rowlark_test", tls: "", caCert: "", clientCert: "", clientKey: "" };
    }),
    Password: vi.fn(async (_name: string) => "saved-secret"),
    FromURL: vi.fn(async (raw: string) => {
      if (!raw.startsWith("postgres://")) throw new Error("not a postgres URL");
      return { engine: "PostgreSQL", name: "", host: "db.example.com", port: "6543", user: "alice", password: "pw", database: "shop", tls: "Verify full", caCert: "", clientCert: "", clientKey: "" };
    }),
    Save: vi.fn(async (old: string, f: { engine: string; name: string }) => {
      const name = f.name || old || `Local ${f.engine}`;
      if (name !== old && connections.some((c) => c.name === name)) throw new Error("a connection with that name already exists");
      const next = { name, engine: f.engine, address: "rowlark@127.0.0.1:5432", server: f.engine };
      connections = old ? connections.map((c) => (c.name === old ? next : c)) : [...connections, next];
      recent = recent.map((n) => (n === old ? name : n));
      return name;
    }),
    Test: vi.fn(async (_old: string, _f: unknown) => {}),
    Rows: vi.fn(async (r: Ref, q: Query) => {
      let list = data;
      const answer = (l: Row[]) => ({ ...pageOf(l, q.offset, q.limit), editable: r.kind === "Tables" });
      if (q.where === "bad") return { ...answer(list), problem: "unknown column" };
      if (q.where === "none") list = [];
      return answer(list);
    }),
    Count: vi.fn(async (_r: Ref, _where: string) => rows),
    CloseTable: vi.fn(async (_r: Ref) => {}),
    Value: vi.fn(async (_r: Ref, id: number, col: number) => ({ ...data[id].cells[col], ...edits.get(`${id}.${col}`), edited: false, was: "", wasNull: false })),
    Edit: vi.fn(async (_r: Ref, id: number, col: number, value: string, isNull: boolean) => {
      if (value === "refuse") throw new Error("the value was refused");
      edits.set(`${id}.${col}`, { text: value, null: isNull });
    }),
    Discard: vi.fn(async (_r: Ref) => edits.clear()),
    Commit: vi.fn(async (_r: Ref) => {
      const n = edits.size;
      for (const [at, v] of edits) {
        const [id, col] = at.split(".").map(Number);
        data[id].cells[col] = { ...v, edited: false, was: "", wasNull: false };
      }
      edits.clear();
      return { done: n, failed: false, message: "", row: -1, col: -1 };
    }),
    Revert: vi.fn(async (_r: Ref, id: number, col: number) => void edits.delete(`${id}.${col}`)),
    Review: vi.fn(async (_r: Ref, where: string) => ({
      title: edits.size ? "Commit will send 1 statement in one transaction" : "SQL that reads these rows",
      sql: edits.size ? "BEGIN;\n\nUPDATE users SET name = 'x' WHERE id = 1;\n\nCOMMIT;" : `SELECT * FROM users${where ? ` WHERE ${where}` : ""};`,
      note: "Shown with the values filled in.",
    })),
    FilterFor: vi.fn(async (_r: Ref, id: number, col: number) => `${columns[col].name} = '${data[id].cells[col].text}'`),
    InsertSQL: vi.fn(async (_r: Ref, id: number) => `INSERT INTO users VALUES (${id + 1});`),
    SelectSQL: vi.fn(async (r: Ref) => `SELECT * FROM ${r.name} LIMIT 100;`),
    IndexSQL: vi.fn(async (r: Ref) => `CREATE INDEX ${r.name}_column_idx ON ${r.name} (column_name);`),
    Parts: vi.fn(async (kind: string) => (kind === "Tables" ? ["Columns", "Indexes"] : ["Columns"])),
    Structure: vi.fn(async (_r: Ref, part: string) => (part === "Indexes" ? text(["Name"], ["users_pkey"]) : text(["Column"], ["id"], ["name"]))),
    Source: vi.fn(async (r: Ref) =>
      r.kind === "Sequences" ? { text: "", properties: text(["Property", "Value"], ["Start", "1"]) } : { text: `CREATE ${r.name}`, properties: text([]) },
    ),
    Warning: vi.fn(async (sql: string) => (/^drop/i.test(sql) ? "DROP removes the object and everything in it." : "")),
    Run: vi.fn(async (_conn: string, _db: string, tab: number, sql: string): Promise<Result> => {
      const ran = sql.startsWith("select");
      if (ran) results.set(tab, data);
      else results.delete(tab);
      return ran
        ? { id: ++runs, ran, failed: false, notices: [], transaction: "", status: `${rows} rows (sample data)`, page: pageOf(data, 0, 1000) }
        : { id: ++runs, ran, failed: false, notices: [], transaction: "", status: "Not run: there is no database yet.", page: text([]) };
    }),
    Stop: vi.fn(async (_conn: string, _tab: number) => {}),
    Results: vi.fn(async (_conn: string, tab: number, offset: number, limit: number) => (results.has(tab) ? pageOf(results.get(tab)!, offset, limit) : text([]))),
    ResultValue: vi.fn(async (_conn: string, tab: number, row: number, col: number) => ({ ...results.get(tab)![row].cells[col] })),
    CloseResult: vi.fn(async (_conn: string, tab: number) => void results.delete(tab)),
  };
  const system = { copy: vi.fn(async (_text: string) => {}), open: vi.fn(async (_url: string) => {}) } satisfies System;
  return { api: api satisfies Api, system };
}
