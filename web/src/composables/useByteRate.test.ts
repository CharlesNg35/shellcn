import { describe, expect, it } from "vitest";
import { ref } from "vue";
import { useByteRate } from "./useByteRate";

describe("useByteRate", () => {
  it("reports each interval's rate as it is by default", () => {
    let bytes: number | null = 0;
    const r = useByteRate(() => bytes, { active: ref(false) });
    r.sample(0);
    expect(r.measured.value).toBe(false);
    bytes = 2048;
    r.sample(1000);
    expect(r.measured.value).toBe(true);
    expect(r.rate.value).toBe(2048);
    bytes = 2048;
    r.sample(2000);
    expect(r.rate.value).toBe(0);
  });

  it("smooths toward the newest sample", () => {
    let bytes: number | null = 0;
    const r = useByteRate(() => bytes, {
      smoothing: 0.5,
      active: ref(false),
    });
    r.sample(0);
    bytes = 1000;
    r.sample(1000);
    bytes = 1000;
    r.sample(2000);
    expect(r.rate.value).toBe(500);
  });

  it("starts over when the count goes away", () => {
    let bytes: number | null = 5000;
    const r = useByteRate(() => bytes, { active: ref(false) });
    r.sample(0);
    bytes = null;
    r.sample(1000);
    expect(r.rate.value).toBe(0);
    bytes = 6000;
    r.sample(2000);
    expect(r.rate.value).toBe(0);
  });
});
