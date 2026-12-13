import { effectScope } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { usePreferencesState } from "@/stores/preferences";
import { useTablePreferences } from "./tablePreferences";

function viewport(short: boolean): void {
  vi.spyOn(window, "matchMedia").mockImplementation(
    (query: string) =>
      ({
        matches: short && query.includes("max-height"),
        media: query,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      }) as unknown as MediaQueryList,
  );
}

function withPreferences<T>(run: () => T): T {
  const scope = effectScope();
  try {
    return scope.run(run) as T;
  } finally {
    scope.stop();
  }
}

beforeEach(() => {
  setActivePinia(createPinia());
  localStorage.clear();
});

afterEach(() => vi.restoreAllMocks());

describe("useTablePreferences", () => {
  it("follows the density preference on a tall viewport", () => {
    viewport(false);
    usePreferencesState().update({ density: "comfortable" });
    withPreferences(() => {
      const prefs = useTablePreferences();
      expect(prefs.density.value).toBe("comfortable");
      expect(prefs.densityLocked.value).toBe(false);
    });
  });

  it("locks compact rows on a short viewport without touching the preference", () => {
    viewport(true);
    usePreferencesState().update({ density: "comfortable" });
    withPreferences(() => {
      const prefs = useTablePreferences();
      expect(prefs.density.value).toBe("compact");
      expect(prefs.densityLocked.value).toBe(true);
    });
    expect(usePreferencesState().values.value.density).toBe("comfortable");
  });
});
