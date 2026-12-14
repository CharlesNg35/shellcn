import { describe, expect, it } from "vitest";
import { ColumnType } from "@/types/projection";
import {
  boolValue,
  formatFieldValue,
  formatValue,
  fullRowKeys,
  isWideField,
  usageCaption,
  usageLevelText,
  usageMainText,
  usageToneClass,
} from "./objectDetailFormat";

describe("objectDetailFormat", () => {
  it("formats duration values from seconds", () => {
    expect(formatValue(3_093_695, ColumnType.Duration)).toBe("35d 19h");
  });

  it("rounds percents instead of printing raw floats", () => {
    expect(formatValue(3.3112582781456954, ColumnType.Percent)).toBe("3.3%");
    expect(formatValue("12", ColumnType.Percent)).toBe("12%");
    expect(formatValue(3.3112, ColumnType.Percent, { precision: 2 })).toBe(
      "3.31%",
    );
  });

  it("groups counts and caps fraction digits on numbers", () => {
    expect(formatValue(1234567, ColumnType.Number)).toBe("1,234,567");
    expect(formatValue("1234567", ColumnType.Number)).toBe("1,234,567");
    expect(formatValue(2.718281828, ColumnType.Number)).toBe("2.72");
    expect(formatValue(5, ColumnType.Number, { precision: 2 })).toBe("5.00");
  });

  it("rounds untyped floats but leaves integers and strings alone", () => {
    expect(formatValue(0.30000000000000004)).toBe("0.3");
    expect(formatValue(5432)).toBe("5432");
    expect(formatValue("v8.4.13")).toBe("v8.4.13");
  });

  it("appends a declared unit to number values", () => {
    expect(
      formatFieldValue(1520.5, {
        key: "ops",
        type: ColumnType.Number,
        unit: "ops/s",
      }),
    ).toBe("1,520.5 ops/s");
  });

  it("reads booleans from bool fields and native booleans", () => {
    expect(boolValue(true)).toBe(true);
    expect(boolValue("false", ColumnType.Bool)).toBe(false);
    expect(boolValue(1, ColumnType.Bool)).toBe(true);
    expect(boolValue("false")).toBeNull();
    expect(boolValue(1)).toBeNull();
    expect(formatValue(true)).toBe("Yes");
    expect(formatValue("false", ColumnType.Bool)).toBe("No");
  });

  it("states used-of-total once, in the caption under the meter", () => {
    const field = {
      key: "mem",
      type: ColumnType.Bytes,
      usage: { usedKey: "used", totalKey: "total" },
    };
    const record = { used: 512 * 1024 ** 2, total: 1024 ** 3 };
    expect(usageMainText(record, field)).toBe("50.0%");
    expect(usageCaption(record, field)).toBe("512.0 MiB of 1.0 GiB");
  });

  it("tones a usage bar by its threshold direction", () => {
    const field = (lowerIsWorse: boolean) => ({
      key: "free",
      usage: { percentKey: "free", warnAt: 20, criticalAt: 5, lowerIsWorse },
    });
    expect(usageToneClass({ free: 3 }, field(true))).toContain("bg-rose-500");
    expect(usageToneClass({ free: 15 }, field(true))).toContain("bg-amber-500");
    expect(usageToneClass({ free: 60 }, field(true))).toContain(
      "bg-primary-500",
    );
    const used = {
      key: "used",
      usage: { percentKey: "used", warnAt: 80, criticalAt: 95 },
    };
    expect(usageToneClass({ used: 96 }, used)).toContain("bg-rose-500");
  });

  it("names a reached level in words, so a critical bar at 0% still reads", () => {
    const zero = {
      key: "used",
      usage: { percentKey: "used", criticalAt: 0 },
    };
    expect(usageLevelText({ used: 0 }, zero)).toEqual({
      label: "Critical",
      class: "text-red-600 dark:text-red-400",
    });
    const free = {
      key: "free",
      usage: { percentKey: "free", warnAt: 20, lowerIsWorse: true },
    };
    expect(usageLevelText({ free: 10 }, free)?.label).toBe("Low");
    expect(usageLevelText({ free: 60 }, free)).toBeNull();
  });
});

describe("isWideField", () => {
  it("gives a long identifier the full row instead of breaking it", () => {
    const field = { key: "image", label: "Image" };
    expect(isWideField(field, "docker.io/library/alpine:3.20")).toBe(true);
    expect(isWideField(field, "0c9b63be424c")).toBe(false);
    expect(isWideField(field, "a short sentence with several words")).toBe(
      false,
    );
  });
});

describe("fullRowKeys", () => {
  const f = (key: string) => ({ key });
  const long = "x".repeat(60);

  it("gives the whole row to a narrow field with no narrow partner", () => {
    const values: Record<string, unknown> = {
      rdn: "cn=a",
      dn: long,
      parent: long,
      type: "person",
      os: "linux",
      last: "1",
    };
    const keys = fullRowKeys(
      ["rdn", "dn", "parent", "type", "os", "last"].map(f),
      (field) => values[field.key],
    );
    expect([...keys]).toEqual(["rdn", "dn", "parent", "last"]);
  });
});
