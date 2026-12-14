import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RELOAD_GUARD_MS, RELOAD_KEY } from "./chunkErrors";
import html from "../../index.html?raw";
import guardSource from "../../public/boot-guard.js?raw";
import themeSource from "../../public/boot-theme.js?raw";
const splashMarkup = /<div id="app">([\s\S]*?)<\/div>\s*<!-- Boot guard/.exec(
  html,
)![1];

interface FakeWindow {
  document: Document;
  sessionStorage: Storage;
  location: { reload: ReturnType<typeof vi.fn> };
  addEventListener: Window["addEventListener"];
  setTimeout: Window["setTimeout"];
  performance: {
    now: () => number;
    getEntriesByType: (type: string) => { responseEnd: number }[];
  };
}

// responseEnd of each finished file, in ms since the page started.
let finished: number[] = [];
let startedAt = 0;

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
    performance: {
      now: () => Date.now() - startedAt,
      getEntriesByType: (type) =>
        type === "resource"
          ? finished.map((responseEnd) => ({ responseEnd }))
          : [],
    },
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
    finished = [];
    startedAt = Date.now();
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

  it("says a slow load is still going before it offers Retry", () => {
    runGuard();
    const slow = document.getElementById("boot-slow")!;
    expect(slow.textContent).toBe("");
    vi.advanceTimersByTime(8_000);
    expect(splash().hasAttribute("data-slow")).toBe(true);
    expect(slow.getAttribute("role")).toBe("status");
    expect(slow.textContent).toMatch(/Still loading/);
    expect(splash().hasAttribute("data-failed")).toBe(false);
  });

  it("offers Retry on time when only the early files loaded and the entry hangs", () => {
    finished = [40, 60, 90];
    runGuard();
    vi.advanceTimersByTime(30_000);
    expect(splash().hasAttribute("data-failed")).toBe(true);
  });

  it("keeps waiting while files are still arriving, then offers Retry once they stop", () => {
    const w = runGuard();
    finished = [50, 24_000];
    vi.advanceTimersByTime(30_000);
    expect(splash().hasAttribute("data-failed")).toBe(false);
    finished.push(36_000);
    vi.advanceTimersByTime(10_000);
    expect(splash().hasAttribute("data-failed")).toBe(false);
    vi.advanceTimersByTime(10_000);
    expect(splash().hasAttribute("data-failed")).toBe(true);
    expect(w.location.reload).not.toHaveBeenCalled();
  });

  it("stands down once the app has mounted", () => {
    const w = runGuard();
    document.getElementById("app")!.innerHTML = "<main>app</main>";
    failEntryScript();
    vi.advanceTimersByTime(30_000);
    expect(w.location.reload).not.toHaveBeenCalled();
  });
});

describe("boot scripts", () => {
  it("are files, so a Content-Security-Policy needs no unsafe-inline", () => {
    const scripts = [
      ...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g),
    ];
    expect(scripts.length).toBeGreaterThan(0);
    for (const [, attrs, body] of scripts) {
      expect(attrs).toMatch(/\bsrc="/);
      expect(body.trim()).toBe("");
    }
  });

  it("loads the guard as a classic script ahead of the entry module", () => {
    const guard = html.indexOf('<script src="/boot-guard.js">');
    const entry = html.indexOf('<script type="module"');
    expect(guard).toBeGreaterThan(-1);
    expect(guard).toBeLessThan(entry);
  });

  it("applies a stored dark theme before the app runs", () => {
    document.documentElement.classList.remove("dark");
    localStorage.setItem("shellcn.theme", "dark");
    new Function(themeSource)();
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    localStorage.removeItem("shellcn.theme");
    document.documentElement.classList.remove("dark");
  });
});
