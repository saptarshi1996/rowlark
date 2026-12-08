import { describe, expect, it } from "vitest";
import { closeTab, current, newQuery, newSpace, openObject, reload } from "../state";
import type { Workspace } from "../types";

const connection = { name: "c", engine: "MySQL", address: "a", server: "MySQL" };
const data = (...names: string[]): Workspace => ({
  connection,
  databases: names.map((name) => ({ name, loaded: true, schemas: [{ name: "", folders: [{ kind: "Tables", objects: [{ name: "t", estimate: "" }] }] }] })),
});

describe("state", () => {
  it("opens nothing for an empty database", () => {
    expect(newSpace({ connection, databases: [] }).tabs).toEqual([]);
    expect(newSpace({ connection, databases: [{ name: "d", loaded: true, schemas: [] }] }).tabs).toEqual([]);
  });

  it("closes tabs of databases that are gone", () => {
    let s = openObject(newSpace(data("a", "b")), "b", "", "Tables", "t");
    s = reload(s, data("a"));
    expect([s.tabs.map((t) => t.db), current(s)?.db, s.db]).toEqual([["a"], "a", "a"]);
    s = reload(s, data("z"));
    expect([s.tabs, s.cur, s.db]).toEqual([[], 0, "z"]);
    expect(reload(s, { connection, databases: [] }).db).toBe("");
  });

  it("gives a new query the lowest number not in use", () => {
    const queries = (s: ReturnType<typeof newSpace>) => s.tabs.filter((t) => !t.name).map((t) => t.title);
    const close = (s: ReturnType<typeof newSpace>, title: string) => closeTab(s, s.tabs.find((t) => t.title === title)!.id);
    let s = newQuery(newSpace(data("a")), "");
    s = newQuery(close(s, "Query 1"), "");
    expect(queries(s)).toEqual(["Query 1"]);
    s = newQuery(newQuery(s, ""), "");
    s = newQuery(close(s, "Query 2"), "");
    expect(queries(s)).toEqual(["Query 1", "Query 3", "Query 2"]);
    // A table that happens to be called like a query does not count.
    s = newQuery(openObject(newSpace(data("a")), "a", "", "Tables", "Query 1"), "");
    expect(queries(s)).toEqual(["Query 1"]);
  });

  it("shows a neighbour when the current tab closes", () => {
    let s = newSpace(data("a", "b", "c"));
    s = openObject(openObject(s, "b", "", "Tables", "t"), "c", "", "Tables", "t");
    const [a, b, c] = s.tabs.map((t) => t.id);
    expect(closeTab(s, a).cur).toBe(c);
    expect(closeTab({ ...s, cur: b }, b).cur).toBe(c);
    expect(closeTab(s, c).cur).toBe(b);
  });
});
