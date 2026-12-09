// What the window does with real connections, where reading takes time, can
// fail, and rows are not there yet.
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { App } from "../App";
import type { Database, Page } from "../types";
import { fake } from "./fake";

afterEach(cleanup);

const click = (el: Element) => fireEvent.click(el);
const button = (name: string | RegExp, within_: HTMLElement = document.body) => within(within_).getByRole("button", { name });
const recent = () => screen.getByRole("region", { name: "Recent connections" });
const sidebar = () => screen.getByRole("navigation", { name: "Objects" });
const item = (name: string) => within(sidebar()).getByText(name).closest("button")!;
const problem = "Reading rows from a server is not connected yet.";
const nothing: Page = { columns: [], rows: [], matched: 0, total: 0, unsaved: 0, problem, editable: false, readOnly: "" };

async function app(change: (f: ReturnType<typeof fake>) => void = () => {}) {
  const f = fake();
  change(f);
  render(<App {...f} />);
  await screen.findByRole("region", { name: "All connections" });
  return f;
}

/** local-postgres, with a second database that has not been read. */
async function workspace(change: (f: ReturnType<typeof fake>) => void = () => {}) {
  const f = await app((f) => {
    const open = f.api.Open.getMockImplementation()!;
    f.api.Open.mockImplementation(async (name) => {
      const w = await open(name);
      return { ...w, databases: [w.databases[0], { name: "analytics", schemas: [], loaded: false }] };
    });
    change(f);
  });
  click(within(recent()).getByText("local-postgres"));
  await screen.findByRole("navigation", { name: "Objects" });
  return f;
}

const analytics: Database = {
  name: "analytics", loaded: true,
  schemas: [{ name: "public", folders: [{ kind: "Tables", objects: [{ name: "events", estimate: "880k" }] }] }],
};

describe("reading a server", () => {
  it("says it is connecting, and ignores a second click meanwhile", async () => {
    let answer = () => {};
    const f = await app((f) => {
      const open = f.api.Open.getMockImplementation()!;
      f.api.Open.mockImplementationOnce((name) => new Promise((done) => { answer = () => done(open(name)); }));
    });
    click(within(recent()).getByText("local-postgres"));
    expect(await screen.findByText("Connecting to local-postgres…")).toBeTruthy();
    click(within(recent()).getByText("local-mysql8"));
    expect(f.api.Open).toHaveBeenCalledTimes(1);
    answer();
    await screen.findByRole("navigation", { name: "Objects" });
    expect(screen.queryByText(/Connecting to/)).toBeNull();
  });

  it("reads a database when it is first opened", async () => {
    let answer = () => {};
    const { api } = await workspace((f) => {
      f.api.Database.mockImplementation(() => new Promise((done) => { answer = () => done(analytics); }));
    });
    expect(api.Database).not.toHaveBeenCalled();
    click(item("analytics"));
    expect(await within(sidebar()).findByText("Loading…")).toBeTruthy();
    expect(api.Database).toHaveBeenCalledWith("local-postgres", "analytics");
    answer();
    click(await within(sidebar()).findByText("public", { selector: "span" }).then(() => within(sidebar()).getAllByText("public").at(-1)!));
    expect(within(sidebar()).queryByText("Loading…")).toBeNull();
    // Closing and opening it again does not read it again.
    click(item("analytics"));
    click(item("analytics"));
    expect(api.Database).toHaveBeenCalledTimes(1);
  });

  it("says when a schema or a database has nothing in it", async () => {
    const { api } = await workspace((f) => {
      f.api.Database.mockResolvedValue({ ...analytics, schemas: [{ name: "public", folders: [] }] });
    });
    const empty = () => within(sidebar()).queryAllByText("Empty").length;
    click(item("analytics"));
    await waitFor(() => expect(within(sidebar()).getAllByText("public")).toHaveLength(2));
    expect(empty()).toBe(0); // not while the schema is closed
    click(within(sidebar()).getAllByText("public")[1]);
    expect(empty()).toBe(1);
    // An engine without schemas has nothing to open under the database.
    api.Database.mockResolvedValue({ name: "analytics", loaded: true, schemas: [] });
    click(document.querySelector(".top .conn")!);
    click(screen.getByRole("menuitem", { name: "Refresh schema" }));
    click(button("Refresh", await screen.findByRole("dialog")));
    await waitFor(() => expect(api.Database).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(within(sidebar()).queryAllByText("public")).toHaveLength(1));
    expect(empty()).toBe(1);
  });

  it("closes a database that cannot be read, and says why", async () => {
    const { api } = await workspace((f) => {
      f.api.Database.mockRejectedValue(new Error("permission denied for database"));
    });
    click(item("analytics"));
    expect(await screen.findByText("permission denied for database")).toBeTruthy();
    expect(item("analytics").getAttribute("aria-expanded")).toBe("false");
    expect(api.Database).toHaveBeenCalledTimes(1);
  });

  it("shows what is missing instead of an empty table", async () => {
    await workspace((f) => {
      f.api.Rows.mockResolvedValue(nothing);
      f.api.Structure.mockResolvedValue(nothing);
      f.api.Source.mockResolvedValue({ text: "", properties: nothing });
    });
    expect(await screen.findByText(problem)).toBeTruthy();
    expect(screen.queryByText("No rows")).toBeNull();
    expect(screen.queryByText(/of 0 rows/)).toBeNull();
    click(button("Structure"));
    await waitFor(() => expect(screen.getByText(problem)).toBeTruthy());
    click(item("Functions"));
    click(item("total"));
    await waitFor(() => expect(screen.getByText(problem)).toBeTruthy());
  });

  it("goes home when a changed connection no longer opens", async () => {
    const { api } = await workspace();
    click(document.querySelector(".top .conn")!);
    click(screen.getByRole("menuitem", { name: "Edit connection" }));
    const box = await screen.findByRole("dialog");
    expect(box.textContent).toContain("kept in your Keychain");
    click(button("Test", box));
    expect(api.Test).toHaveBeenCalledWith("local-postgres", expect.objectContaining({ host: "127.0.0.1" }));
    api.Open.mockRejectedValueOnce(new Error("password authentication failed"));
    click(button("Save", box));
    expect(await screen.findByText("password authentication failed")).toBeTruthy();
    expect(screen.getByRole("region", { name: "All connections" })).toBeTruthy();
  });

  it("reports saved connections that could not be read, and a failed delete", async () => {
    const { api } = await app((f) => {
      const home = f.api.Home.getMockImplementation()!;
      f.api.Home.mockImplementation(async () => ({ ...(await home()), problem: "could not read the saved connections" }));
      f.api.Delete.mockRejectedValue(new Error("the keychain is locked"));
    });
    expect(await screen.findByText("could not read the saved connections")).toBeTruthy();
    click(button("Delete local-mysql8"));
    click(button("Delete", await screen.findByRole("dialog")));
    expect(await screen.findByText("the keychain is locked")).toBeTruthy();
    expect(api.Delete).toHaveBeenCalledWith("local-mysql8");
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

describe("showing the password", () => {
  const field = () => screen.getByLabelText("Password") as HTMLInputElement;
  const edit = async () => {
    click(button("Edit local-mysql8"));
    return screen.findByRole("dialog");
  };

  it("fetches the saved one only when asked, and does not send it back", async () => {
    const { api } = await app();
    await edit();
    expect(api.Password).not.toHaveBeenCalled();
    expect(field().type).toBe("password");
    click(button("Show password"));
    await waitFor(() => expect(field().value).toBe("saved-secret"));
    expect(field().type).toBe("text");
    // Looking is not changing: Test and Save still say "the saved one", which
    // Go will not send to a different host.
    click(button("Test", screen.getByRole("dialog")));
    expect(api.Test).toHaveBeenLastCalledWith("local-mysql8", expect.objectContaining({ password: "" }));
    click(button("Hide password"));
    expect([field().type, field().value]).toEqual(["password", ""]);

    // Changing the shown text makes it the new password, even when emptied.
    click(button("Show password"));
    await waitFor(() => expect(field().value).toBe("saved-secret"));
    fireEvent.change(field(), { target: { value: "saved-secret-2" } });
    click(button("Save", screen.getByRole("dialog")));
    await waitFor(() => expect(api.Save).toHaveBeenLastCalledWith("local-mysql8", expect.objectContaining({ password: "saved-secret-2" })));
  });

  it("shows what is being typed, without asking for anything", async () => {
    const { api } = await app();
    click(button(/New connection/));
    click(button("Continue", await screen.findByRole("dialog")));
    click(button("Show password"));
    fireEvent.change(field(), { target: { value: "typed" } });
    expect([field().type, field().value]).toEqual(["text", "typed"]);
    expect(api.Password).not.toHaveBeenCalled();
  });

  it("says when there is none, or it cannot be read", async () => {
    const { api } = await app();
    await edit();
    api.Password.mockResolvedValueOnce("");
    click(button("Show password"));
    expect(await screen.findByText("No password is saved for this connection.")).toBeTruthy();
    click(button("Hide password"));
    api.Password.mockRejectedValueOnce(new Error("the keychain is locked"));
    click(button("Show password"));
    expect(await screen.findByText("the keychain is locked")).toBeTruthy();
  });
});
