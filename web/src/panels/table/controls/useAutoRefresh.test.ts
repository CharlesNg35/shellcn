import { describe, it, expect, beforeEach } from "vitest";
import {
  formatInterval,
  refreshChoices,
  useAutoRefresh,
} from "./useAutoRefresh";

beforeEach(() => localStorage.clear());

describe("useAutoRefresh", () => {
  it("starts at the manifest cadence and remembers a chosen one per route", () => {
    const a = useAutoRefresh(
      () => 5000,
      () => "pg.sessions",
    );
    expect(a.intervalMs.value).toBe(5000);
    a.choose(10_000);
    expect(a.intervalMs.value).toBe(10_000);
    const again = useAutoRefresh(
      () => 5000,
      () => "pg.sessions",
    );
    expect(again.everyMs.value).toBe(10_000);
    const other = useAutoRefresh(
      () => 5000,
      () => "mysql.processlist",
    );
    expect(other.everyMs.value).toBe(5000);
  });

  it("pauses to zero and resumes; choosing a cadence also resumes", () => {
    const a = useAutoRefresh(
      () => 5000,
      () => "r",
    );
    a.togglePause();
    expect(a.intervalMs.value).toBe(0);
    expect(a.everyMs.value).toBe(5000);
    a.choose(2000);
    expect(a.paused.value).toBe(false);
    expect(a.intervalMs.value).toBe(2000);
  });

  it("is off for a table without a refresh interval", () => {
    const a = useAutoRefresh(
      () => 0,
      () => "r",
    );
    expect(a.configured.value).toBe(false);
    expect(a.intervalMs.value).toBe(0);
    expect(a.choices.value).toEqual([]);
  });

  it("offers the manifest cadence among the choices and formats them", () => {
    expect(refreshChoices(3000)).toEqual([
      2000, 3000, 5000, 10_000, 30_000, 60_000,
    ]);
    expect(formatInterval(2000)).toBe("2 s");
    expect(formatInterval(1500)).toBe("1.5 s");
    expect(formatInterval(60_000)).toBe("1 min");
  });
});
