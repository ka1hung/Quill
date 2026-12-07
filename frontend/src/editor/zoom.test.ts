import { describe, expect, it } from "vitest";
import { nextZoom, wheelZoom } from "./zoom";

describe("zoom", () => {
  it("steps through the SSMS zoom levels", () => {
    expect(nextZoom(100, 1)).toBe(150);
    expect(nextZoom(100, -1)).toBe(70);
    expect(nextZoom(130, -1)).toBe(100);
    expect(nextZoom(400, 1)).toBe(400);
    expect(nextZoom(20, -1)).toBe(20);
  });
  it("wheel changes by 10% within 20%-400%", () => {
    expect(wheelZoom(100, -120)).toBe(110);
    expect(wheelZoom(100, 120)).toBe(90);
    expect(wheelZoom(400, -1)).toBe(400);
    expect(wheelZoom(20, 1)).toBe(20);
  });
});
