import { describe, expect, it } from "vitest";
import { MAX_TALL, mapping } from "../scroll";

const ROW = 32;
const VIEW = 600;

describe("mapping the scrollbar onto rows", () => {
  it("is one to one while the rows fit", () => {
    const m = mapping(200 * ROW, VIEW);
    expect(m.tall).toBe(200 * ROW);
    expect(m.scaled).toBe(false);
    expect(m.offset(1234)).toBe(1234);
    expect(m.top(1234)).toBe(1234);
  });

  it.each([1_200_000, 100_000_000])("reaches both ends of %i rows", (count) => {
    const m = mapping(count * ROW, VIEW);
    // No browser lays out more than this, so the page never gets taller.
    expect(m.tall).toBe(MAX_TALL);
    expect(m.offset(0)).toBe(0);
    expect(m.offset(MAX_TALL - VIEW)).toBe(count * ROW - VIEW);
    expect(m.top(count * ROW - VIEW)).toBe(MAX_TALL - VIEW);
  });

  it("scrolls pixel for pixel near the ends and in proportion between", () => {
    const m = mapping(1_200_000 * ROW, VIEW);
    const end = 1_200_000 * ROW - VIEW;
    expect(m.offset(500)).toBe(500);
    expect(m.offset(MAX_TALL - VIEW - 500)).toBe(end - 500);
    expect(m.offset((MAX_TALL - VIEW) / 2)).toBeCloseTo(end / 2, 0);
    for (const at of [0, 99_000, 5_000_000, 20_000_000, end]) expect(m.offset(m.top(at))).toBeCloseTo(at, 3);
  });
});
