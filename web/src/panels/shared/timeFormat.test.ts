import { describe, expect, it } from "vitest";
import { isUnsetTime, parseTime, relativeTime } from "./timeFormat";

const NOW = new Date("2026-03-15T12:00:00Z");

describe("timeFormat", () => {
  it("says how long ago in the user's locale", () => {
    const ago = (iso: string, locale = "en") =>
      relativeTime(new Date(iso), NOW, locale);
    expect(ago("2026-03-15T11:59:40Z")).toBe("20 seconds ago");
    expect(ago("2026-03-15T11:54:00Z")).toBe("6 minutes ago");
    expect(ago("2026-03-15T09:00:00Z")).toBe("3 hours ago");
    expect(ago("2026-03-14T12:00:00Z")).toBe("yesterday");
    expect(ago("2026-01-10T12:00:00Z")).toBe("2 months ago");
    expect(ago("2024-03-15T12:00:00Z")).toBe("2 years ago");
    expect(ago("2026-03-15T15:00:00Z")).toBe("in 3 hours");
    expect(ago("2026-03-15T09:00:00Z", "fr")).toBe("il y a 3 heures");
  });

  it("treats only Go's zero time as unset, never a real old date", () => {
    expect(isUnsetTime("0001-01-01T00:00:00Z")).toBe(true);
    expect(isUnsetTime("0001-01-01")).toBe(false);
    expect(isUnsetTime("1970-01-01T00:00:00Z")).toBe(false);
    expect(isUnsetTime(0)).toBe(false);
    expect(isUnsetTime("1965-04-02")).toBe(false);
    expect(isUnsetTime("0001-06-01T00:00:00Z")).toBe(false);
    expect(isUnsetTime("2026-03-15T09:00:00Z")).toBe(false);
    expect(parseTime("not a time")).toBeNull();
  });
});
