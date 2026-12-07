import { afterEach, describe, expect, it, vi } from "vitest";
import { getColorScheme, subscribeColorScheme } from "./theme";

function fakeMatchMedia(initial: boolean) {
  const listeners = new Set<() => void>();
  const mql = {
    matches: initial,
    addEventListener: (_: string, fn: () => void) => listeners.add(fn),
    removeEventListener: (_: string, fn: () => void) => listeners.delete(fn),
  };
  vi.stubGlobal("window", { matchMedia: () => mql });
  return {
    set(dark: boolean) {
      mql.matches = dark;
      listeners.forEach((fn) => fn());
    },
    listeners,
  };
}

afterEach(() => vi.unstubAllGlobals());

describe("color scheme", () => {
  it("defaults to light without matchMedia", () => {
    vi.stubGlobal("window", {});
    expect(getColorScheme()).toBe("light");
  });

  it("follows the system and notifies on change", () => {
    const sys = fakeMatchMedia(false);
    expect(getColorScheme()).toBe("light");

    const onChange = vi.fn();
    const unsubscribe = subscribeColorScheme(onChange);
    sys.set(true);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(getColorScheme()).toBe("dark");

    unsubscribe();
    expect(sys.listeners.size).toBe(0);
  });
});
