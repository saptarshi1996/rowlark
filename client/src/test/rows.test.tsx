// Tables on a server: rows arrive in blocks, the count arrives later, reading
// takes time, can fail, and what is no longer wanted is cancelled.
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "../App";
import type { Page, Query, Ref } from "../types";
import { fake } from "./fake";

afterEach(cleanup);

const click = (el: Element) => fireEvent.click(el);
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const grid = () => document.querySelector<HTMLElement>(".gridwrap")!;
const foot = () => document.querySelector<HTMLElement>(".foot")!;
const footSays = (text: string) => waitFor(() => expect(foot().textContent).toContain(text));
const scrollTo = (row: number) => {
  grid().scrollTop = row * 32;
  fireEvent.scroll(grid());
};
const header = (name: string) => within(grid()).getByRole("columnheader", { name: new RegExp(`^${name}`) });

const columns = [
  { name: "id", type: "int4", nullable: false, numeric: true, chars: 4 },
  { name: "note", type: "text", nullable: false, numeric: false, chars: 10 },
];

/** A block of a server table of `size` rows, as app.Service answers it. */
function block(size: number, q: Query): Page {
  const length = Math.max(0, Math.min(q.limit, size - q.offset));
  return {
    columns, total: -1, unsaved: 0, problem: "", editable: false,
    matched: length < q.limit ? q.offset + length : -1,
    rows: Array.from({ length }, (_, i) => {
      const id = q.offset + i;
      return { id, cells: [String(id), `note ${id}`].map((text) => ({ text, null: false, edited: false })) };
    }),
  };
}

const failure = (problem: string): Page => ({ columns: [], rows: [], matched: 0, total: 0, unsaved: 0, problem, editable: false });

/** A promise that can be cancelled, as the bindings give, and answered by hand. */
function held<T>() {
  let answer!: (v: T) => void;
  let refuse!: (e: unknown) => void;
  const cancel = vi.fn(() => refuse(new Error("cancelled")));
  const promise = Object.assign(new Promise<T>((a, r) => { answer = a; refuse = r; }), { cancel });
  return { promise, answer, refuse, cancel };
}

async function open(size: number, change: (f: ReturnType<typeof fake>) => void = () => {}) {
  const f = fake();
  f.api.Rows.mockImplementation(async (_r: Ref, q: Query) => block(size, q));
  f.api.Count.mockImplementation(async () => size);
  change(f);
  render(<App {...f} />);
  const recent = await screen.findByRole("region", { name: "Recent connections" });
  click(within(recent).getByText("local-postgres"));
  await screen.findByRole("navigation", { name: "Objects" });
  return f;
}

describe("a table on a server", () => {
  it("shows how many rows there are, and cannot be edited", async () => {
    const { api, system } = await open(450);
    await screen.findByText("note 0");
    await footSays("450 rows");
    expect(api.Count).toHaveBeenCalledWith(expect.objectContaining({ name: "users" }), "");
    const cell = screen.getByText("note 0");
    click(cell);
    click(cell);
    fireEvent.keyDown(grid(), { key: "Enter" });
    expect(screen.queryByRole("textbox", { name: /^Edit / })).toBeNull();
    fireEvent.contextMenu(cell);
    expect(screen.getByRole("menuitem", { name: "Edit cell" })).toHaveProperty("disabled", true);
    click(screen.getByRole("menuitem", { name: "Copy value" }));
    await waitFor(() => expect(system.copy).toHaveBeenCalled());
    fireEvent.keyDown(window, { key: "s", metaKey: true });
    expect(api.Commit).not.toHaveBeenCalled();
  });

  it("does not count a table it has read to the end", async () => {
    const { api } = await open(7);
    await footSays("7 rows");
    expect(api.Count).not.toHaveBeenCalled();
  });

  it("says what is known while counting, or when counting fails", async () => {
    const count = held<number>();
    await open(450, (f) => f.api.Count.mockImplementation(() => count.promise));
    await footSays("200+ rows · counting…");
    count.refuse(new Error("statement timeout"));
    await waitFor(() => expect(foot().textContent).not.toContain("counting"));
    expect(foot().textContent).toContain("200+ rows");
    // Reading on finds the end without a count.
    scrollTo(190);
    await footSays("400+ rows");
    scrollTo(390);
    await footSays("450 rows");
  });

  it("finds the end when the last block was exactly full", async () => {
    await open(400, (f) => f.api.Count.mockImplementation(() => held<number>().promise));
    await footSays("200+ rows");
    scrollTo(190);
    await footSays("400+ rows");
    scrollTo(399 + 20);
    await footSays("400 rows");
    expect(foot().textContent).not.toContain("+");
  });

  it("says it is loading when that takes a while", async () => {
    const rows = held<Page>();
    await open(7, (f) => f.api.Rows.mockImplementation(() => rows.promise));
    expect(await screen.findByText("Loading…", { selector: ".foot span" })).toBeTruthy();
    rows.answer(block(7, { where: "", sort: -1, desc: false, offset: 0, limit: 200 }));
    await screen.findByText("note 0");
    await waitFor(() => expect(foot().textContent).not.toContain("Loading"));
  });

  it("cancels what is no longer wanted", async () => {
    const waiting: (ReturnType<typeof held<Page>> & { q: Query })[] = [];
    const count = held<number>();
    const { api } = await open(5000, (f) => {
      f.api.Count.mockImplementation(() => count.promise);
      f.api.Rows.mockImplementation((_r, q) => {
        if (q.offset === 0 && q.sort < 0) return Promise.resolve(block(5000, q));
        const h = held<Page>();
        waiting.push({ ...h, q });
        return h.promise;
      });
    });
    await screen.findByText("note 0");
    // Scrolled past before it arrived.
    scrollTo(190);
    await waitFor(() => expect(waiting.map((w) => w.q.offset)).toContain(200));
    const passed = waiting.find((w) => w.q.offset === 200)!;
    scrollTo(0);
    await waitFor(() => expect(passed.cancel).toHaveBeenCalled());
    // Another sort wants other rows.
    click(header("note"));
    await waitFor(() => expect(waiting.at(-1)!.q.sort).toBe(1));
    const sorted = waiting.at(-1)!;
    click(header("note"));
    await waitFor(() => expect(sorted.cancel).toHaveBeenCalled());
    // And closing the tab wants nothing.
    const last = waiting.at(-1)!;
    click(button("Close users"));
    await waitFor(() => expect(last.cancel).toHaveBeenCalled());
    expect(count.cancel).toHaveBeenCalled();
    expect(api.CloseTable).toHaveBeenCalledWith(expect.objectContaining({ name: "users" }));
    expect(screen.queryByText("cancelled")).toBeNull();
  });

  it("starts at the top again after a new filter", async () => {
    const { api } = await open(5000);
    await screen.findByText("note 0");
    await footSays("5000 rows");
    scrollTo(3000);
    await screen.findByText("note 3000");
    click(button(/Filter/));
    fireEvent.change(screen.getByLabelText("WHERE"), { target: { value: "id > 1" } });
    click(button("Apply"));
    await waitFor(() => expect(grid().scrollTop).toBe(0));
    expect(api.Rows).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ where: "id > 1", offset: 0 }));
    await waitFor(() => expect(api.Count).toHaveBeenLastCalledWith(expect.anything(), "id > 1"));
  });

  it("says why a filter was refused", async () => {
    await open(7, (f) => f.api.Rows.mockImplementation(async (_r, q) => (q.where === "nope" ? failure('column "nope" does not exist') : block(7, q))));
    await screen.findByText("note 0");
    click(button(/Filter/));
    const apply = (text: string) => {
      fireEvent.change(screen.getByLabelText("WHERE"), { target: { value: text } });
      click(button("Apply"));
    };
    apply("nope");
    expect(await screen.findByText('column "nope" does not exist')).toBeTruthy();
    expect(screen.queryByRole("columnheader")).toBeNull();
    expect(screen.queryByText("note 0")).toBeNull();
    expect(screen.queryByText("No rows")).toBeNull();
    expect(screen.getByText("Couldn’t read the rows")).toBeTruthy();
    expect(foot().textContent).not.toContain("rows");
    apply("");
    expect(await screen.findByText("note 0")).toBeTruthy();
    expect(screen.queryByText('column "nope" does not exist')).toBeNull();
  });

  it("offers to try again, or without the sort, when nothing can be read", async () => {
    let broken = true;
    const { api } = await open(7, (f) => f.api.Rows.mockImplementation(async (_r, q) => (broken ? failure("connection reset") : block(7, q))));
    expect(await screen.findByText("connection reset")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Remove sort" })).toBeNull();
    broken = false;
    click(button("Try again"));
    expect(await screen.findByText("note 0")).toBeTruthy();

    // A sort the server refuses, still there when the tab is shown again.
    api.Rows.mockImplementation(async (_r, q) => (q.sort >= 0 ? failure("could not identify an ordering operator") : block(7, q)));
    click(header("note"));
    await screen.findByText("could not identify an ordering operator");
    click(button("Structure"));
    click(button("Data"));
    click(await screen.findByRole("button", { name: "Remove sort" }));
    expect(await screen.findByText("note 0")).toBeTruthy();
  });

  it("keeps what it has when a later block fails, and asks again", async () => {
    let fail = true;
    await open(450, (f) => f.api.Rows.mockImplementation(async (_r, q) => {
      if (q.offset === 200 && fail) throw new Error("connection reset");
      return block(450, q);
    }));
    await footSays("450 rows");
    scrollTo(190);
    await footSays("connection reset");
    expect(screen.getByText("note 190")).toBeTruthy();
    fail = false;
    scrollTo(230);
    expect(await screen.findByText("note 230")).toBeTruthy();
    expect(foot().textContent).not.toContain("connection reset");
  });

  it("says why there is nothing to show", async () => {
    await open(0);
    expect(await screen.findByText("No rows")).toBeTruthy();
    expect(screen.getByText("This table is empty.")).toBeTruthy();
    // Column names over nothing are only noise.
    expect(screen.queryByRole("columnheader")).toBeNull();
    expect(screen.queryByRole("button", { name: "Clear filter" })).toBeNull();
  });

  it("offers to clear a filter that matches nothing", async () => {
    await open(7, (f) => f.api.Rows.mockImplementation(async (_r, q) => block(q.where ? 0 : 7, q)));
    await screen.findByText("note 0");
    click(button(/Filter/));
    fireEvent.change(screen.getByLabelText("WHERE"), { target: { value: "id < 0" } });
    click(button("Apply"));
    expect(await screen.findByText("No rows match the filter.")).toBeTruthy();
    click(button("Clear filter"));
    expect(await screen.findByText("note 0")).toBeTruthy();
    expect(screen.queryByLabelText("WHERE")).toBeNull();
  });

  it("speaks of a view as a view", async () => {
    await open(0);
    await screen.findByText("No rows");
    const sidebar = screen.getByRole("navigation", { name: "Objects" });
    click(within(sidebar).getByText("Views"));
    click(within(sidebar).getByText("active_users"));
    expect(await screen.findByText("This view returns no rows.")).toBeTruthy();
  });
});
