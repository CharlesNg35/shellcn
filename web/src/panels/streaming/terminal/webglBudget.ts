// Browsers keep only ~16 live WebGL contexts per page and silently drop the
// oldest beyond that. Terminals stay alive in KeepAlive caches and grid panes, so
// WebGL is granted to the visible ones within a budget; the rest render with the
// DOM renderer, which costs nothing while hidden.
export const WEBGL_CONTEXT_BUDGET = 8;

let active = 0;

export function acquireWebglContext(): boolean {
  if (active >= WEBGL_CONTEXT_BUDGET) return false;
  active += 1;
  return true;
}

export function releaseWebglContext(): void {
  active = Math.max(0, active - 1);
}

export function activeWebglContexts(): number {
  return active;
}

let hardware: boolean | undefined;

const SOFTWARE_RENDERER =
  /swiftshader|llvmpipe|softpipe|software|microsoft basic render/i;

function rendererName(gl: WebGL2RenderingContext): string {
  const info = gl.getExtension("WEBGL_debug_renderer_info");
  return String(
    gl.getParameter(info ? info.UNMASKED_RENDERER_WEBGL : gl.RENDERER) ?? "",
  );
}

// hasHardwareWebgl tells whether WebGL here runs on a GPU. Without one the
// browser falls back to a software rasterizer (SwiftShader, llvmpipe: VMs,
// remote desktops, headless), which is slower than the DOM renderer, so a
// terminal under heavy output would drop to a few frames a second. Chrome
// does not count SwiftShader as a performance caveat, so the renderer's name
// is checked too.
export function hasHardwareWebgl(): boolean {
  if (hardware !== undefined) return hardware;
  let gl: WebGL2RenderingContext | null;
  try {
    gl = document
      .createElement("canvas")
      .getContext("webgl2", { failIfMajorPerformanceCaveat: true });
  } catch {
    gl = null;
  }
  try {
    hardware = gl !== null && !SOFTWARE_RENDERER.test(rendererName(gl));
  } catch {
    hardware = gl !== null;
  }
  try {
    gl?.getExtension("WEBGL_lose_context")?.loseContext();
  } catch {
    // The probe's context is only garbage-collected later.
  }
  return hardware;
}
