import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import {
  chunkError,
  handleChunkError,
  installChunkErrorHandling,
  isChunkLoadError,
  resetChunkErrors,
} from "./chunkErrors";

const failed = () =>
  new TypeError(
    "Failed to fetch dynamically imported module: /assets/View-abc123.js",
  );

beforeEach(() => {
  sessionStorage.clear();
  resetChunkErrors();
});

afterEach(() => vi.useRealTimers());

describe("chunk load errors", () => {
  it("recognises failed dynamic imports and nothing else", () => {
    expect(isChunkLoadError(failed())).toBe(true);
    expect(
      isChunkLoadError(new TypeError("Importing a module script failed.")),
    ).toBe(true);
    expect(
      isChunkLoadError(new Error("Unable to preload CSS for /a.css")),
    ).toBe(true);
    expect(isChunkLoadError(new Error("boom"))).toBe(false);
    expect(
      isChunkLoadError("Failed to fetch dynamically imported module"),
    ).toBe(false);
  });

  it("reloads once, then shows the error instead of looping", () => {
    const reload = vi.fn();
    handleChunkError(failed(), reload);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(chunkError.value).toBeNull();
    // A second failure in the same page waits for the reload under way.
    handleChunkError(failed(), reload);
    expect(reload).toHaveBeenCalledTimes(1);

    resetChunkErrors(); // the reloaded page
    handleChunkError(failed(), reload);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(chunkError.value?.message).toContain("View-abc123");
  });

  it("reloads again once the guard window has passed", () => {
    vi.useFakeTimers();
    const reload = vi.fn();
    handleChunkError(failed(), reload);
    resetChunkErrors();
    vi.advanceTimersByTime(61_000);
    handleChunkError(failed(), reload);
    expect(reload).toHaveBeenCalledTimes(2);
  });

  it("leaves other errors alone", () => {
    const reload = vi.fn();
    handleChunkError(new Error("boom"), reload);
    expect(reload).not.toHaveBeenCalled();
    expect(chunkError.value).toBeNull();
  });

  it("catches a lazy route that fails to load and a failed Vite preload", async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: "/", component: { template: "<div />" } },
        { path: "/broken", component: () => Promise.reject(failed()) },
      ],
    });
    const uninstall = installChunkErrorHandling(router);
    await router.push("/");
    // As if the automatic reload already happened.
    sessionStorage.setItem("shellcn:chunk-reload", String(Date.now()));
    await router.push("/broken").catch(() => undefined);
    expect(chunkError.value).not.toBeNull();

    chunkError.value = null;
    const event = Object.assign(new Event("vite:preloadError"), {
      payload: failed(),
    });
    window.dispatchEvent(event);
    await vi.waitFor(() => expect(chunkError.value).not.toBeNull());
    uninstall();
  });

  it("clears the reload guard after a navigation succeeds", async () => {
    sessionStorage.setItem("shellcn:chunk-reload", String(Date.now()));
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: "/", component: { template: "<div />" } }],
    });
    const uninstall = installChunkErrorHandling(router);
    await router.push("/");
    expect(sessionStorage.getItem("shellcn:chunk-reload")).toBeNull();
    uninstall();
  });
});
