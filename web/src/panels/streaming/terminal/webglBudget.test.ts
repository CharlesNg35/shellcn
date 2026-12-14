import { afterEach, describe, expect, it, vi } from "vitest";

async function probe(context: unknown) {
  vi.resetModules();
  const getContext = vi
    .spyOn(HTMLCanvasElement.prototype, "getContext")
    .mockReturnValue(context as RenderingContext);
  const { hasHardwareWebgl } = await import("./webglBudget");
  return { hasHardwareWebgl, getContext };
}

afterEach(() => vi.restoreAllMocks());

const UNMASKED_RENDERER_WEBGL = 0x9246;

function context(renderer: string, loseContext = vi.fn()) {
  return {
    RENDERER: 0x1f01,
    getExtension: (name: string) =>
      name === "WEBGL_debug_renderer_info"
        ? { UNMASKED_RENDERER_WEBGL }
        : { loseContext },
    getParameter: (p: number) =>
      p === UNMASKED_RENDERER_WEBGL ? renderer : "WebKit WebGL",
  };
}

describe("hasHardwareWebgl", () => {
  it("is false when the browser would only offer software WebGL", async () => {
    const { hasHardwareWebgl, getContext } = await probe(null);
    expect(hasHardwareWebgl()).toBe(false);
    expect(getContext).toHaveBeenCalledWith("webgl2", {
      failIfMajorPerformanceCaveat: true,
    });
  });

  it("is false on a software rasterizer the browser does not flag", async () => {
    const { hasHardwareWebgl } = await probe(
      context("ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero)))"),
    );
    expect(hasHardwareWebgl()).toBe(false);
  });

  it("is true on a GPU, frees the probe's context and asks only once", async () => {
    const loseContext = vi.fn();
    const { hasHardwareWebgl, getContext } = await probe(
      context(
        "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 Direct3D11)",
        loseContext,
      ),
    );
    expect(hasHardwareWebgl()).toBe(true);
    expect(hasHardwareWebgl()).toBe(true);
    expect(loseContext).toHaveBeenCalledOnce();
    expect(getContext).toHaveBeenCalledOnce();
  });
});
