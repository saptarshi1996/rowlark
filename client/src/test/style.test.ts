import { describe, expect, it } from "vitest";
import css from "../style.css?raw";

// jsdom does no layout, so this checks the arithmetic the layout will do.
describe("bars", () => {
  const rule = (selector: string) => css.split("\n").find((l) => l.startsWith(`${selector} {`))!;
  const px = (text: string, property: RegExp) => Number(property.exec(text)![1]);

  it.each([".foot", ".subbar"])("leaves the same gap above, below and beside the controls in %s", (selector) => {
    const bar = rule(selector);
    const border = px(bar, /border-(?:top|bottom): (\d+)px/);
    const control = px(rule(".seg"), / height: (\d+)px/);
    const gap = px(bar, /padding: 0 (\d+)px/);
    // The border is part of the height, so it must not eat into one side.
    expect((px(bar, / height: (\d+)px/) - border - control) / 2).toBe(gap);
  });
});

describe("grid", () => {
  it("aligns every column the same way, headers included", () => {
    const aligned = css.split("\n").filter((l) => /^\.gridwrap [^{]*\bt[hd]\b/.test(l) && l.includes("text-align"));
    expect(aligned.length).toBeGreaterThan(0);
    for (const rule of aligned) expect(rule).toMatch(/text-align: (right|inherit)/);
  });
});

describe("row numbers", () => {
  it("stay in view while the columns scroll sideways", () => {
    expect(css).toMatch(/^\.gridwrap td\.gut, \.gridwrap th\.gut \{[^}]*position: sticky;[^}]*left: 0;/m);
  });

  it("cover the cells that scroll under them, in every row state", () => {
    const gut = css.split("\n").find((l) => l.startsWith(".gridwrap tbody tr td.gut {"))!;
    expect(gut).not.toContain("transparent");
    expect(css).toMatch(/tr:hover td\.gut \{[^}]*background/);
    expect(css).toMatch(/tr\.sel td\.gut \{[^}]*background/);
  });
});

describe("memory", () => {
  // Without a layer of its own, WebKit used twice the memory while a large
  // table was scrolled (measured 2026-12-09: 400 MB against 217 MB).
  it("draws the grid's table on its own layer", () => {
    expect(css).toMatch(/^\.gridwrap table \{[^}]*will-change: transform;/m);
  });
});
