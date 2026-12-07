import { describe, expect, it } from "vitest";
import { prettyText } from "./store";

describe("prettyText", () => {
  it("格式化 JSON，其他原樣", () => {
    expect(prettyText('{"a":1}')).toBe('{\n  "a": 1\n}');
    expect(prettyText("hello")).toBe("hello");
    expect(prettyText("{bad")).toBe("{bad");
  });
});
