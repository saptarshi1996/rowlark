import { describe, expect, it } from "vitest";
import { highlight } from "../highlight";

const kinds = (sql: string) => highlight(sql).filter((t) => t.kind !== "plain" || t.text.trim()).map((t) => [t.kind, t.text]);

describe("SQL colours", () => {
  it("tells keywords, strings, numbers and names apart", () => {
    expect(kinds(`SELECT "id", 'it''s', 1.5e3 FROM \`t\``)).toEqual([
      ["keyword", "SELECT"], ["name", '"id"'], ["plain", ", "], ["string", "'it''s'"], ["plain", ", "], ["number", "1.5e3"],
      ["keyword", "FROM"], ["name", "`t`"],
    ]);
  });

  it("colours comments and dollar quotes, and leaves other words alone", () => {
    expect(kinds("-- note\nselect $a$ x ' $a$ /* c */ users2 $1")).toEqual([
      ["comment", "-- note"], ["keyword", "select"], ["string", "$a$ x ' $a$"], ["comment", "/* c */"], ["plain", " users2 $"], ["number", "1"],
    ]);
  });

  it("runs an unclosed string or comment to the end, and loses no text", () => {
    expect(kinds("'abc\ndef")).toEqual([["string", "'abc\ndef"]]);
    expect(kinds("/* abc")).toEqual([["comment", "/* abc"]]);
    const sql = "select 'a' -- x\n\t fromé \"q\" $$ z";
    expect(highlight(sql).map((t) => t.text).join("")).toBe(sql);
    expect(highlight("")).toEqual([]);
  });
});
