import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RELOAD_GUARD_MS, RELOAD_KEY } from "./chunkErrors";
import html from "../../index.html?raw";

const guardSource = /<script data-boot-guard>([\s\S]*?)<\/script>/.exec(
  html,
)![1];
const splashMarkup = /<div id="app">([\s\S]*?)<\/div>\s*<!-- Boot guard/.exec(
  html,
)![1];

interface FakeWindow {
  document: Document;
  sessionStorage: Storage;
  location: { reload: ReturnType<typeof vi.fn> };
  addEventListener: Window["addEventListener"];
  setTimeout: Window["setTimeout"];
}

function runGuard(): FakeWindow {
  document.body.innerHTML = `<div id="app">${splashMarkup}</div>`;
  const listeners: Array<() => void> = [];
  const w: FakeWindow = {
    document,
    sessionStorage,
    location: { reload: vi.fn() },
    addEventListener: ((type: string, fn: EventListener, capture: boolean) => {
      window.addEventListener(type, fn, capture);
      listeners.push(() => window.removeEventListener(type, fn, capture));
    }) as Window["addEventListener"],
    setTimeout: ((fn: () => void, ms: number) =>
      window.setTimeout(fn, ms)) as Window["setTimeout"],
  };
  new Function("window", guardSource)(w);
  cleanups.push(...listeners);
  return w;
}

function failEntryScript(): void {
  const script = document.createElement("script");
  document.body.appendChild(script);
  script.dispatchEvent(new Event("error"));
}

const splash = () => document.getElementById("boot-splash")!;
let cleanups: Array<() => void> = [];

describe("boot guard", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    sessionStorage.clear();
  });
  afterEach(() => {
    cleanups.forEach((c) => c());
    cleanups = [];
    vi.useRealTimers();
  });

  it("uses the chunk-error policy of the app", () => {
    expect(guardSource).toContain(`"${RELOAD_KEY}"`);
    expect(guardSource).toContain(`GUARD_MS = ${RELOAD_GUARD_MS}`);
  });

  it("reloads once when the entry chunk fails to load", () => {
    const w = runGuard();
    failEntryScript();
    expect(w.location.reload).toHaveBeenCalledTimes(1);
    expect(sessionStorage.getItem(RELOAD_KEY)).not.toBeNull();
    expect(splash().hasAttribute("data-failed")).toBe(false);
  });

  it("shows the error with Retry when it fails again after the reload", () => {
    sessionStorage.setItem(RELOAD_KEY, String(Date.now()));
    const w = runGuard();
    failEntryScript();
    expect(w.location.reload).not.toHaveBeenCalled();
    expect(splash().hasAttribute("data-failed")).toBe(true);
    const retry = document.getElementById("boot-retry")!;
    expect(document.activeElement).toBe(retry);

    retry.click();
    expect(w.location.reload).toHaveBeenCalledTimes(1);
    expect(sessionStorage.getItem(RELOAD_KEY)).toBeNull();
  });

  it("shows Retry without reloading when the load hangs", () => {
    const w = runGuard();
    vi.advanceTimersByTime(30_000);
    expect(w.location.reload).not.toHaveBeenCalled();
    expect(splash().hasAttribute("data-failed")).toBe(true);
  });

  it("stands down once the app has mounted", () => {
    const w = runGuard();
    document.getElementById("app")!.innerHTML = "<main>app</main>";
    failEntryScript();
    vi.advanceTimersByTime(30_000);
    expect(w.location.reload).not.toHaveBeenCalled();
  });
});
