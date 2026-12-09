import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App, TOAST_MS } from "../App";
import { shortcutList } from "../Dialogs";
import { hintFor } from "../ObjectView";
import { MAX_TALL } from "../scroll";
import { fake, LONG, NASTY } from "./fake";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const click = (el: Element) => fireEvent.click(el);
const button = (name: string | RegExp, within_: HTMLElement = document.body) => within(within_).getByRole("button", { name });
const dialog = () => screen.getByRole("dialog");
const key = (k: string, more: object = {}) => fireEvent.keyDown(window, { key: k, ...more });
const cmd = (k: string, more: object = {}) => key(k, { metaKey: true, ...more });
const type = (el: Element, value: string) => fireEvent.change(el, { target: { value } });
const gone = (what: () => unknown) => waitFor(() => expect(what()).toBeNull());
const tabs = () => screen.queryAllByRole("tab").map((t) => t.textContent);

async function home(rows?: number) {
  const f = fake(rows);
  render(<App {...f} />);
  await screen.findByRole("region", { name: "All connections" });
  return f;
}

const all = () => screen.getByRole("region", { name: "All connections" });
const recent = () => screen.getByRole("region", { name: "Recent connections" });

/** The workspace of local-postgres, showing its first table. */
async function workspace(rows?: number) {
  const f = await home(rows);
  click(within(recent()).getByText("local-postgres"));
  await screen.findByText("person 0");
  return f;
}

const sidebar = () => screen.getByRole("navigation", { name: "Objects" });
const item = (name: string) => within(sidebar()).getByText(name).closest("button")!;
const cells = (row: number) => document.querySelectorAll(".gridwrap tbody tr:not([aria-hidden])")[row].querySelectorAll("td");
const grid = () => document.querySelector<HTMLElement>(".gridwrap")!;

async function editor(row: number, col: number) {
  click(cells(row)[col + 1]);
  click(cells(row)[col + 1]);
  const el = (await screen.findByRole("textbox", { name: /^Edit / })) as HTMLTextAreaElement;
  await waitFor(() => expect(document.activeElement).toBe(el));
  return el;
}

async function stage(row: number, col: number, value: string) {
  const el = await editor(row, col);
  type(el, value);
  fireEvent.keyDown(el, { key: "Enter" });
}

async function menu(label: string) {
  click(document.querySelector(".top .conn")!);
  click(screen.getByRole("menuitem", { name: label }));
  return screen.findByRole("dialog");
}

describe("home page", () => {
  it("lists recent and all connections", async () => {
    await home();
    expect(within(recent()).getAllByText("Just now")).toHaveLength(2);
    expect(within(recent()).getByText("⌘1")).toBeTruthy();
    expect(within(all()).getByText("PostgreSQL 16.4")).toBeTruthy();
    expect(screen.getByText("v0.1.0")).toBeTruthy();
  });

  it("shows the shortcuts", async () => {
    await home();
    click(button("Shortcuts"));
    for (const [what, keys] of shortcutList) {
      expect(within(dialog()).getByText(what)).toBeTruthy();
      expect(within(dialog()).getByText(keys)).toBeTruthy();
    }
    click(button("Close", dialog()));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("opens the repository, or shows its address", async () => {
    const { system } = await home();
    click(button("GitHub"));
    expect(system.open).toHaveBeenCalledWith("https://example.com/rowlark");
    system.open.mockRejectedValueOnce(new Error("no browser"));
    click(button("GitHub"));
    expect((await screen.findByRole("dialog")).textContent).toContain("https://example.com/rowlark");
    key("Escape");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("deletes a connection after asking, naming it in full", async () => {
    const { api } = await home();
    click(button(`Delete ${LONG}`));
    const box = await screen.findByRole("dialog");
    expect(box.textContent).toContain(LONG);
    expect(box.textContent).not.toContain("unsaved");
    click(button("Cancel", box));
    expect(api.Delete).not.toHaveBeenCalled();

    click(button(`Delete ${LONG}`));
    click(button("Delete", await screen.findByRole("dialog")));
    expect(await screen.findByText("Connection deleted")).toBeTruthy();
    expect(screen.queryByText(LONG)).toBeNull();
  });

  it("still works with nothing in it", async () => {
    await home();
    for (const name of ["local-postgres", "local-mysql8", LONG]) {
      click(button(`Delete ${name}`));
      click(button("Delete", await screen.findByRole("dialog")));
      await gone(() => screen.queryByRole("button", { name: `Delete ${name}` }));
    }
    expect(screen.getByText("No connections yet.")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Recent connections" })).toBeNull();
    cmd("1");
    expect(button(/New connection/)).toBeTruthy();
  });

  it("opens recent connections by number", async () => {
    await home();
    cmd("2");
    await screen.findByText("person 0");
    expect(document.querySelector(".top .conn b")!.textContent).toBe("local-mysql8");
    cmd("9"); // there is no ninth
    cmd("p");
    expect(dialog()).toBeTruthy();
    cmd("n"); // a dialog is open: shortcuts wait
    expect(dialog().getAttribute("aria-label")).toBe("Search");
    key("Escape");
    cmd("o", { shiftKey: true });
    expect(await screen.findByRole("region", { name: "All connections" })).toBeTruthy();
    cmd("p"); // nothing to search on the home page
    cmd("t");
    key("x");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("keeps a failure on screen until closed", async () => {
    const { api } = await home();
    api.Open.mockRejectedValueOnce(new Error("server said no"));
    click(within(all()).getByText("local-mysql8"));
    expect((await screen.findByRole("alert")).textContent).toContain("server said no");
    click(button("Close", screen.getByRole("alert")));
    expect(screen.queryByRole("alert")).toBeNull();
    api.Form.mockRejectedValueOnce("gone");
    click(button("Edit local-mysql8"));
    expect((await screen.findByRole("alert")).textContent).toContain("gone");
  });
});

describe("connection dialog", () => {
  it("adds a connection from a pasted URL and connects", async () => {
    const { api } = await home();
    click(button(/New connection/));
    click(button(/MariaDB/, dialog()));
    click(button("Continue", dialog()));
    expect((screen.getByRole("textbox", { name: "Port" }) as HTMLInputElement).value).toBe("3306");
    click(button("Back", dialog()));
    click(button("Import from URL", dialog()));
    const url = screen.getByRole("textbox", { name: "URL" });
    type(url, "nonsense");
    expect(await screen.findByText("not a postgres URL")).toBeTruthy();
    type(url, "");
    await gone(() => screen.queryByText("not a postgres URL"));
    type(url, "postgres://alice:pw@db.example.com:6543/shop");
    await waitFor(() => expect(api.FromURL).toHaveBeenCalledTimes(2));
    click(button("Continue", dialog()));
    const value = (name: string) => (screen.getByLabelText(name) as HTMLInputElement).value;
    expect([value("Host"), value("Port"), value("User"), value("Password"), value("Database"), value("TLS")]).toEqual(
      ["db.example.com", "6543", "alice", "pw", "shop", "Verify full"]);

    type(screen.getByLabelText("Name"), "local-mysql8");
    click(button("Connect", dialog()));
    expect(await screen.findByText("a connection with that name already exists")).toBeTruthy();
    type(screen.getByLabelText("Name"), "mine");
    click(button("Connect", dialog()));
    await screen.findByText("person 0");
    expect(document.querySelector(".top .conn b")!.textContent).toBe("mine");
  });

  it("saves without connecting, tests, and cancels", async () => {
    const { api } = await home();
    cmd("n");
    click(button("Continue", dialog()));
    const tls = () => (screen.getByLabelText("TLS") as HTMLSelectElement).value;
    expect(tls()).toBe("Off");
    type(screen.getByLabelText("Host"), "db.example.com");
    expect(tls()).toBe("Verify full"); // a remote host starts verified
    type(screen.getByLabelText("TLS"), "Require");
    type(screen.getByLabelText("Port"), "7000");
    type(screen.getByLabelText("User"), "u");
    type(screen.getByLabelText("Password"), "p");
    type(screen.getByLabelText("Database"), "d");

    click(button("Test", dialog()));
    expect(await screen.findByText("● Connected")).toBeTruthy();
    expect(api.Test).toHaveBeenCalledWith("", expect.objectContaining({ host: "db.example.com", port: "7000", tls: "Require", password: "p" }));
    api.Test.mockRejectedValueOnce(new Error("connection refused"));
    click(button("Test", dialog()));
    expect(await screen.findByText("connection refused")).toBeTruthy();

    click(button("Save", dialog()));
    expect(await screen.findByText("Connection saved")).toBeTruthy();
    expect(within(all()).getByText("Local PostgreSQL")).toBeTruthy();

    cmd("n");
    click(button("Cancel", dialog()));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("edits a connection from the home page", async () => {
    await home();
    click(button("Edit local-mysql8"));
    const box = await screen.findByRole("dialog");
    expect((screen.getByLabelText("Password") as HTMLInputElement).placeholder).toBe("Unchanged");
    type(screen.getByLabelText("Name"), "renamed");
    click(button("Save", box));
    expect(await screen.findByText("Connection saved")).toBeTruthy();
    expect(within(all()).getByText("renamed")).toBeTruthy();
  });
});

describe("connection menu", () => {
  it("edits the open connection and keeps its tabs under the new name", async () => {
    await workspace();
    click(item("orders"));
    await menu("Edit connection");
    type(screen.getByLabelText("Name"), "renamed");
    click(button("Save", dialog()));
    await waitFor(() => expect(document.querySelector(".top .conn b")!.textContent).toBe("renamed"));
    expect(tabs()).toEqual(["users", "orders"]);
  });

  it("closes on a click outside", async () => {
    await workspace();
    click(document.querySelector(".top .conn")!);
    expect(screen.getByRole("menu").textContent).toContain("PostgreSQL 16.4 · Connected");
    fireEvent.mouseDown(document.querySelector(".catch")!);
    expect(screen.queryByRole("menu")).toBeNull();
    click(document.querySelector(".top .conn")!);
    click(document.querySelector(".top .conn")!);
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("asks before refreshing and reconnecting", async () => {
    const { api } = await workspace();
    for (const [label, ok, done] of [["Refresh schema", "Refresh", "Schema refreshed"], ["Reconnect", "Reconnect", "Reconnected"]]) {
      click(button("Cancel", await menu(label)));
      const before = api.Open.mock.calls.length;
      click(button(ok, await menu(label)));
      expect(await screen.findByText(done)).toBeTruthy();
      expect(api.Open.mock.calls.length).toBe(before + 1);
      expect(tabs()).toEqual(["users"]);
    }
  });

  it("disconnects, saying what is lost", async () => {
    const { api } = await workspace();
    await stage(0, 2, "gold");
    await screen.findByText("1 unsaved");
    const box = await menu("Disconnect");
    expect(box.textContent).toContain("1 unsaved change will be lost.");
    click(button("Disconnect", box));
    expect(await screen.findByText("Disconnected")).toBeTruthy();
    expect(api.Disconnect).toHaveBeenCalledWith("local-postgres");
    expect(all()).toBeTruthy();
    // Opening it again starts fresh.
    click(within(all()).getByText("local-postgres"));
    await screen.findByText("person 0");
    expect(tabs()).toEqual(["users"]);
  });

  it("deletes the open connection and goes home", async () => {
    await workspace();
    click(button("Cancel", await menu("Delete connection")));
    expect(tabs()).toEqual(["users"]);
    click(button("Delete", await menu("Delete connection")));
    expect(await screen.findByText("Connection deleted")).toBeTruthy();
    expect(within(all()).queryByText("local-postgres")).toBeNull();
  });
});

describe("sidebar, tabs and search", () => {
  it("opens objects, reusing their tabs", async () => {
    await workspace();
    expect(item("users").getAttribute("aria-current")).toBe("true");
    click(item("orders"));
    expect(tabs()).toEqual(["users", "orders"]);
    click(item("users"));
    expect(tabs()).toEqual(["users", "orders"]);
    expect(screen.getByRole("tab", { name: "users" }).getAttribute("aria-selected")).toBe("true");
    click(screen.getByRole("tab", { name: "orders" }));
    expect(item("orders").getAttribute("aria-current")).toBe("true");

    click(item("Tables")); // collapse
    expect(within(sidebar()).queryByText("users")).toBeNull();
    click(item("billing"));
    click(item("rowlark_test"));
    expect(within(sidebar()).queryByText("billing")).toBeNull();
  });

  it("closes tabs, but not ones with unsaved changes", async () => {
    await workspace();
    await stage(0, 2, "gold");
    await screen.findByText("1 unsaved");
    click(item("orders"));
    click(button("Close users"));
    expect(await screen.findByText(/Commit or discard the unsaved changes in users/)).toBeTruthy();
    expect(tabs()).toHaveLength(2);
    click(button("Close orders"));
    expect(tabs()).toEqual(["users●"]);
    click(await screen.findByRole("button", { name: "Discard" }));
    await waitFor(() => expect(tabs()).toEqual(["users"]));
    click(button("Close users"));
    expect(screen.getByText(/Pick a table on the left/)).toBeTruthy();
  });

  it("keeps the tabs while another connection is shown", async () => {
    await workspace();
    click(item("orders"));
    click(button("Connections"));
    click(within(await screen.findByRole("region", { name: "All connections" })).getByText("local-mysql8"));
    await screen.findByText("person 0");
    expect(tabs()).toEqual(["users"]);
    cmd("o", { shiftKey: true });
    click(within(await screen.findByRole("region", { name: "All connections" })).getByText("local-postgres"));
    await waitFor(() => expect(tabs()).toEqual(["users", "orders"]));
  });

  it("searches only the open connection", async () => {
    await workspace();
    click(button(/^Search/));
    const input = screen.getByRole("textbox", { name: "Search" });
    type(input, "zzz");
    expect(screen.getByText("Nothing matches.")).toBeTruthy();
    fireEvent.submit(input.closest("form")!); // nothing to open
    type(input, "REFUND");
    fireEvent.submit(input.closest("form")!);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(tabs()).toEqual(["users", "refunds"]);
    expect(item("refunds").getAttribute("aria-current")).toBe("true");

    cmd("k");
    click(within(dialog()).getByText("active_users"));
    expect(tabs()).toContain("active_users");
    cmd("p");
    fireEvent.mouseDown(dialog()); // inside stays
    expect(dialog()).toBeTruthy();
    fireEvent.mouseDown(dialog().parentElement!);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("shows the whole text of anything cut off", async () => {
    await workspace();
    const name = within(sidebar()).getByText("orders");
    Object.defineProperty(name, "scrollWidth", { value: 300, configurable: true });
    fireEvent.mouseOver(name);
    expect(name.title).toBe("orders");
    Object.defineProperty(name, "scrollWidth", { value: 0, configurable: true });
    fireEvent.mouseOver(name);
    expect(name.title).toBe("");
    fireEvent.mouseOver(grid());
  });
});

describe("table data", () => {
  it("shows database text as text, never as markup", async () => {
    await workspace();
    expect(cells(2)[2].textContent).toBe(NASTY);
    expect(document.querySelector("img")).toBeNull();
    expect(cells(1)[2].textContent).toBe("NULL");
  });

  it("stages an edit, then commits it", async () => {
    const { api } = await workspace();
    await stage(0, 1, "Ada");
    expect(await screen.findByText("1 unsaved")).toBeTruthy();
    expect(cells(0)[2].className).toContain("edited");
    // The tab hears of it one render after the count is drawn.
    await waitFor(() => expect(tabs()).toEqual(["users●"]));
    cmd("s");
    expect(await screen.findByText("1 change committed to sample data")).toBeTruthy();
    await gone(() => screen.queryByText("1 unsaved"));
    expect(cells(0)[2].textContent).toBe("Ada");

    await stage(0, 1, "Grace");
    await stage(0, 2, "free");
    click(await screen.findByRole("button", { name: /Commit/ }));
    expect(await screen.findByText("2 changes committed to sample data")).toBeTruthy();
    const commits = api.Commit.mock.calls.length;
    cmd("s"); // nothing to commit: no message
    await waitFor(() => expect(api.Commit.mock.calls.length).toBe(commits + 1));
  });

  it("makes the toast go away", async () => {
    await workspace();
    await stage(0, 1, "Ada");
    await screen.findByText("1 unsaved");
    vi.useFakeTimers();
    cmd("s");
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(screen.getByText(/committed/)).toBeTruthy();
    await act(() => vi.advanceTimersByTimeAsync(TOAST_MS));
    expect(screen.queryByText(/committed/)).toBeNull();
  });

  it("changes nothing when the editor is left as it was", async () => {
    const { api } = await workspace();
    let el = await editor(1, 1); // a NULL
    fireEvent.keyDown(el, { key: "Enter" });
    el = await editor(0, 1);
    type(el, "x");
    fireEvent.keyDown(el, { key: "Escape" });
    fireEvent.blur(el);
    expect(api.Edit).not.toHaveBeenCalled();
    // Clicking away saves.
    click(cells(3)[2]);
    el = await editor(0, 1);
    click(el);
    fireEvent.keyDown(el, { key: "Enter", shiftKey: true });
    type(el, "y");
    fireEvent.blur(el);
    await waitFor(() => expect(api.Edit).toHaveBeenCalledWith(expect.anything(), 0, 1, "y", false));
  });

  it("keeps Windows line endings", async () => {
    const { api } = await workspace();
    api.Value.mockResolvedValueOnce({ text: "a\r\nb", null: false, edited: false, was: "", wasNull: false });
    const el = await editor(0, 1);
    expect(el.value).toBe("a\nb");
    type(el, "a\nc");
    fireEvent.keyDown(el, { key: "Enter" });
    await waitFor(() => expect(api.Edit).toHaveBeenCalledWith(expect.anything(), 0, 1, "a\r\nc", false));
  });

  it("says why an edit was refused", async () => {
    await workspace();
    await stage(0, 1, "refuse");
    expect(await screen.findByText("the value was refused")).toBeTruthy();
  });

  it("moves with the keys and copies the whole value", async () => {
    const { system } = await workspace();
    fireEvent.keyDown(grid(), { key: "ArrowDown" }); // nothing selected yet
    click(cells(0)[1]);
    for (const k of ["ArrowDown", "ArrowDown", "ArrowRight", "ArrowLeft", "ArrowRight", "ArrowUp", "Tab"]) fireEvent.keyDown(grid(), { key: k });
    expect(cells(1)[3].className).toContain("cur"); // Tab went right
    fireEvent.keyDown(grid(), { key: "Tab", shiftKey: true });
    expect(cells(1)[2].className).toContain("cur");
    fireEvent.keyDown(grid(), { key: "c", metaKey: true });
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith("NULL"));
    expect(await screen.findByText("Copied.")).toBeTruthy();
    fireEvent.keyDown(grid(), { key: "Enter" });
    const el = await screen.findByRole("textbox", { name: "Edit name" });
    fireEvent.keyDown(grid(), { key: "ArrowDown" }); // the editor has the keys now
    fireEvent.keyDown(el, { key: "Escape" });
    for (let i = 0; i < 10; i++) fireEvent.keyDown(grid(), { key: "ArrowDown" });
    expect(cells(4)[2].className).toContain("cur");
  });

  it("has a menu that adds and removes no rows", async () => {
    const { api, system } = await workspace();
    const open = (row: number, col: number) => {
      fireEvent.contextMenu(cells(row)[col + 1]);
      return screen.getByRole("menu");
    };
    const pick = (name: string) => click(screen.getByRole("menuitem", { name }));
    expect(open(0, 1).textContent).not.toMatch(/Delete|Duplicate/);
    pick("Set to NULL");
    await waitFor(() => expect(api.Edit).toHaveBeenCalledWith(expect.anything(), 0, 1, "", true));
    open(0, 2);
    expect((screen.getByRole("menuitem", { name: "Set to NULL" }) as HTMLButtonElement).disabled).toBe(true);
    pick("Copy value");
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith("pro"));
    open(0, 0);
    pick("Copy row as INSERT");
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith("INSERT INTO users VALUES (1);"));
    open(0, 0);
    pick("Edit cell");
    expect(await screen.findByRole("textbox", { name: "Edit id" })).toBeTruthy();
    open(1, 0);
    fireEvent.mouseDown(document.querySelector(".catch")!);
    open(1, 0);
    fireEvent.contextMenu(document.querySelector(".catch")!);
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("filters, says when the filter is wrong, and does not sort from the header", async () => {
    const { api } = await workspace();
    expect(screen.getByText("1–5 of 5 rows")).toBeTruthy();
    const head = () => screen.getByRole("columnheader", { name: /^id/ });
    click(head());
    expect(head().getAttribute("aria-sort")).toBeNull();
    expect(cells(0)[1].textContent).toBe("1");

    const where = screen.getByRole("textbox", { name: "WHERE" }); // always there
    type(where, "none");
    fireEvent.submit(where.closest("form")!);
    expect(await screen.findByText("0 of 5 rows")).toBeTruthy();
    expect(screen.getByText("No rows")).toBeTruthy();
    type(where, "bad");
    click(button("Apply"));
    expect(await screen.findByText("unknown column")).toBeTruthy();
    click(button("Clear WHERE"));
    await waitFor(() => expect(api.Rows).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ where: "" })));
    expect((screen.getByRole("textbox", { name: "WHERE" }) as HTMLInputElement).value).toBe("");
  });

  it("marks the key, and says why a table without one is read only", async () => {
    const { api } = await workspace();
    expect(within(screen.getByRole("columnheader", { name: /^id/ })).getByTitle("Primary key")).toBeTruthy();
    expect(within(screen.getByRole("columnheader", { name: /^name/ })).queryByTitle("Primary key")).toBeNull();
    const orig = api.Rows.getMockImplementation()!;
    api.Rows.mockImplementation(async (r, q) => ({ ...(await orig(r, q)), editable: false, readOnly: "this table has no primary key" }));
    click(item("orders"));
    expect(await screen.findByText("Read-only: this table has no primary key.")).toBeTruthy();
  });

  it("shows a commit the server refused, and keeps the edits", async () => {
    const { api } = await workspace();
    await stage(0, 1, "x");
    api.Commit.mockResolvedValueOnce({ done: 0, failed: true, message: "null value in column violates not-null", row: 0, col: 1 });
    click(await screen.findByRole("button", { name: /Commit/ }));
    const bar = await screen.findByRole("alert");
    expect(bar.textContent).toContain("Nothing was saved.");
    expect(bar.textContent).toContain("violates not-null");
    expect(cells(0)[2].className).toContain("bad"); // the cell the server named
    expect(screen.getByText("1 unsaved")).toBeTruthy();
    click(button("Dismiss"));
    expect(screen.queryByRole("alert")).toBeNull();
    // Without a cell to blame, the bar says it all.
    api.Commit.mockResolvedValueOnce({ done: 0, failed: true, message: "connection lost", row: -1, col: -1 });
    click(button(/Commit/));
    expect((await screen.findByRole("alert")).textContent).toContain("connection lost");
    api.Commit.mockRejectedValueOnce(new Error("gone"));
    click(button(/Commit/));
    expect(await screen.findByText("gone")).toBeTruthy();
    click(button(/Commit/)); // and it goes through the next time
    await gone(() => screen.queryByRole("alert"));
  });

  it("asks before discarding more than one change", async () => {
    const { api } = await workspace();
    await stage(0, 1, "x");
    click(await screen.findByRole("button", { name: "Discard" })); // one change is thrown away at once
    await waitFor(() => expect(api.Discard).toHaveBeenCalledTimes(1));
    await gone(() => screen.queryByText("1 unsaved"));
    await stage(0, 1, "x");
    await screen.findByText("1 unsaved");
    await stage(1, 1, "y");
    await screen.findByText("2 unsaved");
    click(button("Discard"));
    expect(dialog().textContent).toContain("2 unsaved changes");
    click(button("Cancel"));
    expect(api.Discard).toHaveBeenCalledTimes(1);
    click(button("Discard"));
    click(within(dialog()).getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(api.Discard).toHaveBeenCalledTimes(2));
    await gone(() => screen.queryByText("2 unsaved"));
  });

  it("takes back one cell, with a menu or ⌘Z, and tells what it was", async () => {
    const { api } = await workspace();
    await stage(0, 1, "x");
    await stage(1, 1, "y");
    await screen.findByText("2 unsaved");
    expect(cells(0)[2].title).toBe("Was: person 0");
    expect(cells(1)[2].title).toBe("Was: NULL");
    fireEvent.contextMenu(cells(0)[2]);
    click(screen.getByRole("menuitem", { name: "Revert cell" }));
    await waitFor(() => expect(api.Revert).toHaveBeenCalledWith(expect.anything(), 0, 1));
    await screen.findByText("1 unsaved");
    fireEvent.contextMenu(cells(2)[2]); // nothing to revert here
    expect((screen.getByRole("menuitem", { name: "Revert cell" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.mouseDown(document.querySelector(".catch")!);
    click(cells(1)[2]);
    fireEvent.keyDown(grid(), { key: "z", metaKey: true });
    await waitFor(() => expect(api.Revert).toHaveBeenLastCalledWith(expect.anything(), 1, 1));
    await gone(() => screen.queryByText("1 unsaved"));
    fireEvent.keyDown(grid(), { key: "z", metaKey: true }); // nothing left to undo
    expect(api.Revert).toHaveBeenCalledTimes(2);
  });

  it("edits with F2, and Tab saves and goes to the next cell", async () => {
    const { api } = await workspace();
    click(cells(0)[2]);
    fireEvent.keyDown(grid(), { key: "F2" });
    const el = (await screen.findByRole("textbox", { name: "Edit name" })) as HTMLTextAreaElement;
    await waitFor(() => expect(document.activeElement).toBe(el));
    type(el, "z");
    fireEvent.keyDown(el, { key: "Tab" });
    await waitFor(() => expect(api.Edit).toHaveBeenCalledWith(expect.anything(), 0, 1, "z", false));
    await waitFor(() => expect(cells(0)[3].className).toContain("cur"));
    expect(screen.queryByRole("textbox", { name: /^Edit / })).toBeNull();
  });

  it("shows a whole value on Space, and stages a change from it", async () => {
    const { api, system } = await workspace();
    click(cells(0)[2]);
    fireEvent.keyDown(grid(), { key: " " });
    const area = (await screen.findByRole("textbox", { name: "Value of name" })) as HTMLTextAreaElement;
    expect(area.value).toBe("person 0");
    expect((button("Stage change") as HTMLButtonElement).disabled).toBe(true);
    click(button("Copy"));
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith("person 0"));
    type(area, "longer");
    click(button("Stage change"));
    await waitFor(() => expect(api.Edit).toHaveBeenCalledWith(expect.anything(), 0, 1, "longer", false));
    expect(screen.queryByRole("dialog")).toBeNull();
    // From the menu, and a NULL reads as empty.
    fireEvent.contextMenu(cells(1)[2]);
    click(screen.getByRole("menuitem", { name: "View value" }));
    expect(((await screen.findByRole("textbox", { name: "Value of name" })) as HTMLTextAreaElement).value).toBe("");
    click(button("Copy"));
    await waitFor(() => expect(system.copy).toHaveBeenLastCalledWith("NULL"));
    click(button("Close"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("reviews the SQL only when asked", async () => {
    const { api, system } = await workspace();
    expect(document.querySelector(".review")).toBeNull();
    click(button("Review SQL"));
    expect(await screen.findByText("SQL that reads these rows")).toBeTruthy();
    expect(document.querySelector(".review pre")!.textContent).toBe("SELECT * FROM users;");
    await stage(0, 1, "x"); // it follows what is staged
    expect(await screen.findByText(/Commit will send 1 statement/)).toBeTruthy();
    click(button("Copy"));
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith(expect.stringContaining("UPDATE users")));
    click(within(document.querySelector(".review") as HTMLElement).getByRole("button", { name: "Close" }));
    expect(document.querySelector(".review")).toBeNull();
    api.Review.mockRejectedValueOnce(new Error("no review"));
    click(button("Review SQL"));
    expect(await screen.findByText("no review")).toBeTruthy();
    click(button("Open in SQL tab"));
    expect(tabs().length).toBeGreaterThan(1);
  });

  it("filters by a cell's value, from the menu, and clears with Esc or ×", async () => {
    const { api } = await workspace();
    fireEvent.contextMenu(cells(0)[3]);
    click(screen.getByRole("menuitem", { name: "Filter by this value" }));
    const where = screen.getByRole("textbox", { name: "WHERE" }) as HTMLInputElement;
    await waitFor(() => expect(where.value).toBe("plan = 'pro'"));
    await waitFor(() => expect(api.Rows).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ where: "plan = 'pro'" })));
    fireEvent.keyDown(where, { key: "Escape" });
    await waitFor(() => expect(where.value).toBe(""));
    await waitFor(() => expect(api.Rows).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ where: "" })));
    cmd("f");
    expect(document.activeElement).toBe(where);
    api.FilterFor.mockRejectedValueOnce(new Error("no filter"));
    fireEvent.contextMenu(cells(0)[3]);
    click(screen.getByRole("menuitem", { name: "Filter by this value" }));
    expect(await screen.findByText("no filter")).toBeTruthy();
    // Applying the same filter again reads again.
    type(where, "id > 1");
    fireEvent.submit(where.closest("form")!);
    await waitFor(() => expect(api.Rows).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ where: "id > 1" })));
    const reads = api.Rows.mock.calls.length;
    fireEvent.submit(where.closest("form")!);
    await waitFor(() => expect(api.Rows.mock.calls.length).toBeGreaterThan(reads));
  });

  it("hints at a condition using the table's own columns", async () => {
    await workspace();
    expect((screen.getByRole("textbox", { name: "WHERE" }) as HTMLInputElement).placeholder).toBe("id = … AND name IS NULL");
    expect(hintFor(["id"])).toBe("id = …");
    expect(hintFor(["Odd Name", "id", "note"])).toBe("id = … AND note IS NULL"); // names needing quotes are skipped
    expect(hintFor(["Odd Name"])).toBe("");
    expect(hintFor([])).toBe("");
  });

  it("holds only the rows near the view", async () => {
    const { api } = await workspace(5000);
    const drawn = () => document.querySelectorAll(".gridwrap tbody tr:not([aria-hidden])").length;
    expect(drawn()).toBeLessThan(60);
    for (let block = 1; block <= 6; block++) {
      grid().scrollTop = block * 200 * 32;
      fireEvent.scroll(grid());
      await screen.findByText(`person ${block * 200}`);
      expect(drawn()).toBeLessThan(60);
    }
    expect(api.Rows).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ offset: 1200, limit: 200 }));
    // The first block was dropped, so coming back asks for it again.
    const before = api.Rows.mock.calls.length;
    grid().scrollTop = 0;
    fireEvent.scroll(grid());
    await screen.findByText("person 0");
    expect(api.Rows.mock.calls.length).toBeGreaterThan(before);
  });

  it("lets a column be resized", async () => {
    await workspace();
    const width = () => (document.querySelectorAll(".gridwrap col")[1] as HTMLElement).style.width;
    const before = parseInt(width());
    const grip = document.querySelector(".grip")!;
    const drag = (from: number, to: number) => {
      fireEvent(grip, new MouseEvent("pointerdown", { bubbles: true, clientX: from }));
      fireEvent(window, new MouseEvent("pointermove", { clientX: to }));
      fireEvent(window, new MouseEvent("pointerup"));
    };
    drag(100, 130);
    expect(parseInt(width())).toBe(before + 30);
    fireEvent(window, new MouseEvent("pointermove", { clientX: 500 })); // let go: no longer resizing
    expect(parseInt(width())).toBe(before + 30);
    drag(500, 0);
    expect(parseInt(width())).toBe(64);
    click(grip); // not a sort
    expect(screen.getByRole("columnheader", { name: /^id/ }).getAttribute("aria-sort")).toBeNull();
  });
});

describe("structure and other objects", () => {
  it("shows the parts of a table", async () => {
    const { system } = await workspace();
    click(button("Structure"));
    await screen.findByRole("button", { name: "Indexes" });
    expect([...document.querySelectorAll(".gridwrap td.gut")].map((c) => c.textContent)).toEqual(["1", "2"]); // rows are numbered here too
    click(await screen.findByRole("cell", { name: "name" }));
    fireEvent.keyDown(grid(), { key: "Enter" }); // read only
    fireEvent.keyDown(grid(), { key: "c", metaKey: true });
    expect(system.copy).toHaveBeenCalledWith("name");
    click(button("Indexes"));
    expect(await screen.findByText("users_pkey")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /new index/i })).toBeNull(); // changing structure is done in SQL
  });

  it("says when a table has none of a part", async () => {
    const { api } = await workspace();
    click(button("Structure"));
    const orig = api.Structure.getMockImplementation()!;
    api.Structure.mockImplementation(async (r, part) => (part === "Indexes" ? { ...(await orig(r, "Columns")), rows: [], matched: 0, total: 0 } : orig(r, part)));
    click(await screen.findByRole("button", { name: "Indexes" }));
    expect(await screen.findByText("users has no indexes.")).toBeTruthy();
    // A server that cannot read it says why, in its own words.
    api.Structure.mockImplementation(async () => ({ ...(await orig({} as never, "Columns")), columns: [], rows: [], problem: "permission denied for table users" }));
    click(button("Columns"));
    expect(await screen.findByText("permission denied for table users")).toBeTruthy();
  });

  it("writes a query for the table", async () => {
    await workspace();
    click(button("Query"));
    expect(((await screen.findByRole("textbox", { name: "SQL" })) as HTMLTextAreaElement).value).toBe("SELECT * FROM users LIMIT 100;");
  });

  it("keeps views and functions read only", async () => {
    const { api, system } = await workspace();
    click(item("Views"));
    click(item("active_users"));
    await waitFor(() => expect(api.Rows).toHaveBeenLastCalledWith(expect.objectContaining({ name: "active_users" }), expect.anything()));
    await screen.findByText("person 0");
    click(cells(0)[1]);
    click(cells(0)[1]);
    fireEvent.keyDown(grid(), { key: "Enter" });
    expect(screen.queryByRole("textbox", { name: /^Edit/ })).toBeNull();
    fireEvent.contextMenu(cells(0)[1]);
    expect((screen.getByRole("menuitem", { name: "Edit cell" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.mouseDown(document.querySelector(".catch")!);

    click(button("Source"));
    expect(await screen.findByText("CREATE active_users")).toBeTruthy();
    click(button("Open in SQL tab"));
    expect(((await screen.findByRole("textbox", { name: "SQL" })) as HTMLTextAreaElement).value).toBe("CREATE active_users");

    click(item("Functions"));
    click(item("total"));
    expect(await screen.findByText("CREATE total")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Data" })).toBeNull();

    click(item("Sequences"));
    click(item("users_id_seq"));
    click(await screen.findByRole("cell", { name: "Start" }));
    fireEvent.keyDown(grid(), { key: "c", metaKey: true });
    expect(system.copy).toHaveBeenCalledWith("Start");
    expect(screen.queryByRole("button", { name: "Open in SQL tab" })).toBeNull();
  });
});

describe("queries", () => {
  async function query() {
    const f = await workspace();
    cmd("t");
    const sql = (await screen.findByRole("textbox", { name: "SQL" })) as HTMLTextAreaElement;
    return { ...f, sql };
  }

  it("runs the whole editor", async () => {
    const { api, system, sql } = await query();
    type(sql, "select * from users");
    cmd("Enter");
    expect(await screen.findByText("5 rows (sample data)")).toBeTruthy();
    click(cells(1)[2]);
    fireEvent.keyDown(grid(), { key: "c", metaKey: true });
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith("NULL"));
    click(cells(0)[2]);
    fireEvent.keyDown(grid(), { key: "c", metaKey: true });
    await waitFor(() => expect(system.copy).toHaveBeenCalledWith("person 0"));

    type(sql, "select 1; other");
    sql.setSelectionRange(0, 8); // a selection does not change what runs
    click(button(/Run/));
    await waitFor(() => expect(api.Run).toHaveBeenLastCalledWith("local-postgres", "rowlark_test", expect.any(Number), "select 1; other"));
    sql.setSelectionRange(0, 0);
    type(sql, "update nothing");
    click(button(/Run/));
    expect(await screen.findByText("Not run: there is no database yet.")).toBeTruthy();
    // The tab keeps its text and result while another is shown.
    click(screen.getByRole("tab", { name: "users" }));
    click(screen.getByRole("tab", { name: "Query 1" }));
    expect(screen.getByText("Not run: there is no database yet.")).toBeTruthy();
  });

  it("copies the query, or just the selection", async () => {
    const { system, sql } = await query();
    const pick = (from: number, to: number) => {
      // React reads the selection of the focused field when the mouse comes up.
      sql.focus();
      fireEvent.focusIn(sql);
      sql.setSelectionRange(from, to);
      fireEvent.mouseUp(sql);
    };
    expect((button(/^Cop/) as HTMLButtonElement).disabled).toBe(true);
    type(sql, "select 1;  select 2");
    click(button(/^Cop/));
    expect(system.copy).toHaveBeenLastCalledWith("select 1;  select 2");
    expect(await screen.findByRole("button", { name: /^Copied/ })).toBeTruthy();

    // ⌘C does the same from the editor, and the button says so for a moment.
    await waitFor(() => expect(button(/^Cop/).textContent).toBe("Copy⌘C"), { timeout: 3000 });
    sql.focus();
    cmd("c");
    await waitFor(() => expect(system.copy).toHaveBeenCalledTimes(2));
    expect(await screen.findByRole("button", { name: /^Copied/ })).toBeTruthy();

    pick(11, 19);
    click(button(/^Cop/));
    expect(system.copy).toHaveBeenLastCalledWith("select 2");
    expect(await screen.findByRole("button", { name: /^Copied/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Run selection/ })).toBeNull();

    // Blank space is not a selection worth copying.
    pick(9, 11);
    click(button(/^Cop/));
    expect(system.copy).toHaveBeenLastCalledWith("select 1;  select 2");
    system.copy.mockRejectedValueOnce(new Error("no clipboard"));
    click(button(/^Cop/));
    expect(await screen.findByText("no clipboard")).toBeTruthy();
  });

  it("numbers the lines of the editor and scrolls the numbers with it", async () => {
    const { sql } = await query();
    const numbers = () => document.querySelector<HTMLElement>(".linenos div")!;
    expect(numbers().textContent).toBe("1");
    type(sql, "select 1\n\nfrom t\n");
    expect(numbers().textContent).toBe("1\n2\n3\n4");
    // Long lines must not wrap, or the numbers would stop matching them.
    expect(sql.getAttribute("wrap")).toBe("off");
    fireEvent.scroll(sql, { target: { scrollTop: 48 } });
    expect(numbers().style.transform).toBe("translateY(-48px)");
  });

  it("pages through a large result and copies whole values from it", async () => {
    const f = await workspace(5000);
    cmd("t");
    const sql = await screen.findByRole("textbox", { name: "SQL" });
    type(sql, "select * from users");
    cmd("Enter");
    expect(await screen.findByText("5000 rows (sample data)")).toBeTruthy();
    fireEvent.scroll(grid(), { target: { scrollTop: 4990 * 32 } });
    expect(await screen.findByText("person 4999")).toBeTruthy();
    expect(f.api.Results).toHaveBeenCalledWith("local-postgres", expect.any(Number), 4800, 200);

    // Typing in the editor must not throw the rows away.
    const asked = f.api.Results.mock.calls.length;
    type(sql, "select * from users limit 1");
    expect(f.api.Results.mock.calls.length).toBe(asked);

    const cell = screen.getByText("person 4999");
    click(cell);
    fireEvent.keyDown(grid(), { key: "c", metaKey: true });
    await waitFor(() => expect(f.system.copy).toHaveBeenLastCalledWith("person 4999"));
    expect(f.api.ResultValue).toHaveBeenLastCalledWith("local-postgres", expect.any(Number), 4999, 1);

    // Closing the tab lets Go forget the rows.
    click(button("Close Query 1"));
    expect(f.api.CloseResult).toHaveBeenCalledWith("local-postgres", expect.any(Number));
  });

  it("asks before a destructive statement but never blocks it", async () => {
    const { api, sql } = await query();
    type(sql, "drop table users");
    click(button(/Run/));
    click(button("Cancel", await screen.findByRole("dialog")));
    expect(api.Run).not.toHaveBeenCalled();
    click(button(/Run/));
    const box = await screen.findByRole("dialog");
    expect(box.textContent).toContain("DROP removes");
    expect(box.textContent).toContain("drop table users");
    click(button("Confirm", box));
    await waitFor(() => expect(api.Run).toHaveBeenCalledWith("local-postgres", "rowlark_test", expect.any(Number), "drop table users"));
  });

  it("shows a failure to run", async () => {
    const { api, sql } = await query();
    type(sql, "select 1");
    api.Run.mockRejectedValueOnce(new Error("lost the server"));
    click(button(/Run/));
    expect(await screen.findByText("lost the server")).toBeTruthy();
  });

  it("opens an empty tab from the tab bar", async () => {
    await workspace();
    click(button("New query"));
    expect(tabs()).toEqual(["users", "Query 1"]);
  });
});

describe("very large tables", () => {
  const spacers = () => [...document.querySelectorAll<HTMLElement>(".gridwrap tbody tr[aria-hidden]")].reduce((a, r) => a + parseFloat(r.style.height), 0);

  it("scrolls to the last row without a page taller than a browser can draw", async () => {
    await workspace(600_000);
    const el = grid();
    const drawn = el.querySelectorAll("tbody tr:not([aria-hidden])").length;
    expect(spacers() + drawn * 32).toBe(MAX_TALL);
    fireEvent.scroll(el, { target: { scrollTop: MAX_TALL - 604 } });
    expect(await screen.findByText("person 599999")).toBeTruthy();
  });

  it("moves by the wheel's own distance, not the scrollbar's", async () => {
    await workspace(600_000);
    const el = grid();
    Object.defineProperty(el, "scrollTop", { value: 0, writable: true });
    const wheel = (more: object) => fireEvent.wheel(el, more);
    const firstShown = () => Number(cells(0)[0].textContent);

    // Far down, where one scrollbar pixel stands for several rows' pixels.
    fireEvent.scroll(el, { target: { scrollTop: 5_000_000 } });
    const from = firstShown();
    wheel({ deltaY: 32 * 100 });
    await waitFor(() => expect(firstShown()).toBe(from + 100));
    // Its own echo from the scrollbar does not move the rows again.
    fireEvent.scroll(el);
    expect(firstShown()).toBe(from + 100);
    wheel({ deltaY: -100, deltaMode: 1 }); // in lines
    await waitFor(() => expect(firstShown()).toBe(from));
    wheel({ deltaY: 1, deltaMode: 2 }); // a page
    await waitFor(() => expect(firstShown()).toBeGreaterThan(from));
    // Sideways and pinch gestures are left to the browser.
    const now = firstShown();
    wheel({ deltaX: 50, deltaY: 1 });
    wheel({ deltaY: 500, ctrlKey: true });
    expect(firstShown()).toBe(now);
  });
});

describe("the logo", () => {
  it("stands beside the name, and says nothing to a screen reader", async () => {
    await home();
    const title = screen.getByRole("heading", { level: 1, name: "Rowlark" });
    expect(title.querySelector("svg.logo")?.getAttribute("aria-hidden")).toBe("true");
  });
});
