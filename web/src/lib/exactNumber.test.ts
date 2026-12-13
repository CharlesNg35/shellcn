import { describe, expect, it } from "vitest";
import { exactNumber, plainDecimal } from "./exactNumber";

describe("exactNumber", () => {
  it("keeps values a JS number cannot hold as text", () => {
    expect(exactNumber("9007199254740993")).toBe("9007199254740993");
    expect(exactNumber("0.10000000000000000001")).toBe(
      "0.10000000000000000001",
    );
    expect(exactNumber(" 42 ")).toBe(42);
    expect(exactNumber("-1.5")).toBe(-1.5);
  });

  it("never sends exponent notation", () => {
    expect(exactNumber("1e3")).toBe(1000);
    expect(exactNumber("1.5E2")).toBe(150);
    expect(exactNumber("-1.5e-2")).toBe(-0.015);
    expect(exactNumber("1e30")).toBe("1000000000000000000000000000000");
    expect(exactNumber("12345678901234567890e-2")).toBe("123456789012345678.9");
  });
});

describe("plainDecimal", () => {
  it("moves the point without losing a digit", () => {
    expect(plainDecimal(".5e1")).toBe("5");
    expect(plainDecimal("5.e0")).toBe("5");
    expect(plainDecimal("1.50e1")).toBe("15");
    expect(plainDecimal("-2e-3")).toBe("-0.002");
    expect(plainDecimal("0e5")).toBe("0");
    expect(plainDecimal("+7e1")).toBe("70");
  });
});
