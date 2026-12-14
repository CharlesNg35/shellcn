import { afterEach, describe, expect, it, vi } from "vitest";

afterEach(() => {
  vi.doUnmock("dompurify");
  vi.resetModules();
});

describe("sanitizeSvg", () => {
  it("retries a failed DOMPurify load on the next call", async () => {
    let calls = 0;
    vi.doMock("dompurify", () => {
      calls += 1;
      if (calls === 1) throw new Error("chunk load failed");
      return { default: { sanitize: (s: string) => `clean:${s}` } };
    });
    const { sanitizeSvg } = await import("./svgSanitizer");
    await expect(sanitizeSvg("<svg/>")).rejects.toThrow();
    await expect(sanitizeSvg("<svg/>")).resolves.toBe("clean:<svg/>");
  });
});
