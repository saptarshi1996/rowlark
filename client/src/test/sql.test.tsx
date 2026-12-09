// Running SQL on a server: it takes time, can be cancelled, fails, warns, and
// can leave a transaction open.
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { App } from "../App";
import type { Result } from "../types";
import { fake } from "./fake";

afterEach(cleanup);

const click = (el: Element) => fireEvent.click(el);
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const noButton = (name: string | RegExp) => expect(screen.queryByRole("button", { name })).toBeNull();
const sidebar = () => screen.getByRole("navigation", { name: "Objects" });
const foot = () => document.querySelector<HTMLElement>(".foot")!;
const run = () => click(button(/^Run/));
const runKey = () => fireEvent.keyDown(window, { key: "Enter", metaKey: true });

const done = (over: Partial<Result> = {}): Result => ({
  id: 1, ran: false, failed: false, status: "Done · 5 ms", notices: [], transaction: "",
  page: { columns: [], rows: [], matched: 0, total: 0, unsaved: 0, problem: "", editable: false, readOnly: "" },
  ...over,
});

/** Answers each run by hand. */
function held(f: ReturnType<typeof fake>) {
  const answers: { answer: (r: Result) => void; refuse: (e: Error) => void }[] = [];
  f.api.Run.mockImplementation(() => new Promise<Result>((answer, refuse) => void answers.push({ answer, refuse })));
  return answers;
}

async function query(sql = "select 1") {
  const f = fake();
  render(<App {...f} />);
  const recent = await screen.findByRole("region", { name: "Recent connections" });
  click(within(recent).getByText("local-postgres"));
  await screen.findByText("person 0");
  click(button("New query"));
  fireEvent.change(await screen.findByRole("textbox", { name: "SQL" }), { target: { value: sql } });
  return f;
}

describe("a running query", () => {
  it("can be cancelled, and is not started twice", async () => {
    const f = await query();
    const answers = held(f);
    run();
    expect(await screen.findByText("Running…")).toBeTruthy();
    noButton(/^Run/);
    runKey();
    click(button("Cancel"));
    expect(f.api.Stop).toHaveBeenCalledWith("local-postgres", expect.any(Number));
    answers[0].answer(done({ status: "Cancelled after 2.0 s" }));
    expect(await screen.findByText("Cancelled after 2.0 s")).toBeTruthy();
    expect(f.api.Run).toHaveBeenCalledTimes(1);
    noButton("Cancel");
    runKey();
    await waitFor(() => expect(f.api.Run).toHaveBeenCalledTimes(2));
  });

  it("carries on while another tab is shown", async () => {
    const f = await query();
    const answers = held(f);
    run();
    await screen.findByText("Running…");
    click(screen.getByRole("tab", { name: "users" }));
    await screen.findByText("person 0");
    click(screen.getByRole("tab", { name: "Query 1" }));
    expect(screen.getByText("Running…")).toBeTruthy();
    click(screen.getByRole("tab", { name: "users" }));
    answers[0].answer(done({ status: "Done · 1 row changed · 5 ms" }));
    await waitFor(() => expect(f.api.Run).toHaveBeenCalled());
    click(screen.getByRole("tab", { name: "Query 1" }));
    expect(await screen.findByText("Done · 1 row changed · 5 ms")).toBeTruthy();
  });

  it("can be run again after the call itself fails", async () => {
    const f = await query();
    const answers = held(f);
    run();
    await screen.findByText("Running…");
    answers[0].refuse(new Error("lost the server"));
    expect(await screen.findByText("lost the server")).toBeTruthy();
    expect(button(/^Run/)).toBeTruthy();
    expect(screen.queryByText("Running…")).toBeNull();
  });
});

describe("what a query says", () => {
  it("shows the server's error", async () => {
    const f = await query("selec 1");
    f.api.Run.mockResolvedValue(done({ failed: true, status: 'syntax error at or near "selec"' }));
    run();
    expect(await screen.findByText("Query failed")).toBeTruthy();
    expect(screen.getByText('syntax error at or near "selec"')).toBeTruthy();
  });

  it("shows notices as plain text", async () => {
    const f = await query();
    f.api.Run.mockResolvedValue(done({ notices: ["NOTICE: <b>careful</b>", "NOTICE: <b>careful</b>"] }));
    run();
    expect(await screen.findAllByText("NOTICE: <b>careful</b>")).toHaveLength(2);
    expect(document.querySelector("b")?.textContent).not.toBe("careful");
  });

  it("says which database it runs in, and when a transaction is left open", async () => {
    const f = await query("begin");
    expect(foot().textContent).toContain("rowlark_test");
    expect(foot().textContent).not.toContain("Transaction");
    f.api.Run.mockResolvedValueOnce(done({ transaction: "open" }));
    run();
    await waitFor(() => expect(foot().textContent).toContain("Transaction open"));
    f.api.Run.mockResolvedValueOnce(done({ transaction: "aborted", failed: true, status: "boom" }));
    run();
    await waitFor(() => expect(foot().textContent).toContain("Transaction failed: run ROLLBACK"));
  });

  it("opens a table's query in the table's database", async () => {
    const f = await query();
    click(screen.getByRole("tab", { name: "users" }));
    // Looking into another database does not move the table.
    click(within(sidebar()).getByText("postgres"));
    click(button("Query"));
    await screen.findByRole("textbox", { name: "SQL" });
    run();
    await waitFor(() => expect(f.api.Run).toHaveBeenLastCalledWith("local-postgres", "rowlark_test", expect.any(Number), expect.any(String)));
    // A new query goes to the database of the tab last looked at.
    click(screen.getByRole("tab", { name: "users" }));
    click(button("New query"));
    expect(foot().textContent).toContain("rowlark_test");
  });
});
