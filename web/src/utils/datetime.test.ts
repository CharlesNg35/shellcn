import { describe, expect, it } from "vitest";
import { formatDateTime, formatRelative } from "./datetime";

const at = Date.UTC(2026, 0, 2, 3, 4, 5);

describe("formatDateTime", () => {
  it("renders ISO 8601 in UTC", () => {
    expect(formatDateTime(at, { dateFormat: "iso", timeZone: "utc" })).toBe(
      "2026-01-02T03:04:05Z",
    );
  });

  it("renders ISO in a named zone", () => {
    expect(
      formatDateTime(at, { dateFormat: "iso", timeZone: "Asia/Tokyo" }),
    ).toBe("2026-01-02 12:04:05");
  });

  it("renders relative times against now", () => {
    expect(
      formatDateTime(
        at,
        { dateFormat: "relative", timeZone: "local" },
        at + 3 * 3600_000,
      ),
    ).toBe("3 hours ago");
  });

  it("renders the locale format in the chosen zone", () => {
    const text = formatDateTime(at, { dateFormat: "locale", timeZone: "utc" });
    expect(text).toContain("2026");
    expect(text).toMatch(/3:04:05/);
  });

  it("returns empty for missing values and echoes unparseable ones", () => {
    const prefs = { dateFormat: "iso", timeZone: "utc" } as const;
    expect(formatDateTime(null, prefs)).toBe("");
    expect(formatDateTime("not a date", prefs)).toBe("not a date");
  });
});

describe("formatRelative", () => {
  it("says just now for recent times", () => {
    expect(formatRelative(at, at + 10_000)).toBe("just now");
  });

  it("uses minutes below an hour", () => {
    expect(formatRelative(at, at + 5 * 60_000)).toBe("5 minutes ago");
  });
});
