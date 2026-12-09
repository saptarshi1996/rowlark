// Columns are as wide as what is in them, no wider.
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Grid, widthOf } from "../Grid";
import type { Row } from "../types";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const columns = [
  { name: "id", type: "int4", nullable: false, key: false, numeric: true, chars: 2 },
  { name: "email", type: "text", nullable: false, key: false, numeric: false, chars: 3 },
];
const rows = (...values: string[][]): Row[] => values.map((v, id) => ({ id, cells: v.map((text) => ({ text, null: false, edited: false, was: "", wasNull: false })) }));
const widths = () => [...document.querySelectorAll("col")].map((c) => parseInt(c.style.width));
const draw = (list: Row[], names = columns) => <Grid columns={names} count={list.length} rowAt={(i) => list[i]} />;

describe("column widths", () => {
  it("leaves spare space empty instead of stretching", () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1600);
    render(draw(rows(["1", "u1"])));
    // The header needs room for its name.
    expect(widths()).toEqual([widthOf(2), widthOf(5)]);
    expect(document.querySelector("table")!.style.width).toBe(`${widthOf(2) + widthOf(5)}px`);
  });

  it("widens for longer values further down, and does not narrow again", () => {
    const long = rows(["48000000000", "someone@example.com"]);
    const view = render(draw(rows(["1", "u1"])));
    view.rerender(draw(long));
    expect(widths()).toEqual([widthOf(11), widthOf(19)]);
    view.rerender(draw(rows(["1", "u1"])));
    expect(widths()).toEqual([widthOf(11), widthOf(19)]);
    // Other columns are measured afresh.
    view.rerender(draw(rows(["1", "u1"]), [columns[0], { ...columns[1], name: "login" }]));
    expect(widths()).toEqual([widthOf(2), widthOf(5)]);
  });
});
