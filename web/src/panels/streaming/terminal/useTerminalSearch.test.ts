import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, ref, shallowRef } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import type { Terminal } from "@xterm/xterm";
import { useTerminalSearch } from "./useTerminalSearch";
import { RegexVerdict, type RegexVerdict as Verdict } from "./regexProbe";
import type { RegexScan } from "./regexScan";

interface FakeAddon {
  findNext: ReturnType<typeof vi.fn>;
  findPrevious: ReturnType<typeof vi.fn>;
  ownRefresh: ReturnType<typeof vi.fn>;
  _updateMatches: () => void;
}

const addons = vi.hoisted(() => [] as FakeAddon[]);
const addonShape = vi.hoisted(() => ({ hook: true }));

vi.mock("@xterm/addon-search", () => ({
  SearchAddon: class {
    findNext = vi.fn();
    findPrevious = vi.fn();
    clearDecorations = vi.fn();
    onDidChangeResults = vi.fn(() => ({ dispose() {} }));
    ownRefresh = vi.fn();
    _updateMatches = () => this.ownRefresh();
    constructor() {
      if (!addonShape.hook) {
        delete (this as { _updateMatches?: unknown })._updateMatches;
      }
      addons.push(this as unknown as FakeAddon);
    }
  },
}));

type Probe = (scan: RegexScan, signal: AbortSignal) => Promise<Verdict>;

const writeListeners = new Set<() => void>();

function written(): void {
  writeListeners.forEach((listener) => listener());
}

// What the addon sees after output: the write event, then its own refresh hook.
function outputArrives(): void {
  written();
  addons[0]._updateMatches();
}

function fakeTerminal(rows: Array<{ text: string; wrapped?: boolean }>) {
  return {
    loadAddon() {},
    onWriteParsed: (listener: () => void) => {
      writeListeners.add(listener);
      return { dispose: () => writeListeners.delete(listener) };
    },
    onResize: () => ({ dispose() {} }),
    getSelection: () => "",
    clearSelection: vi.fn(),
    buffer: {
      active: {
        length: rows.length,
        getLine: (i: number) =>
          rows[i] && {
            isWrapped: rows[i].wrapped ?? false,
            translateToString: () => rows[i].text,
          },
      },
    },
  } as unknown as Terminal;
}

function setup(probe: Probe) {
  let search!: ReturnType<typeof useTerminalSearch>;
  const term = shallowRef<Terminal | null>(
    fakeTerminal([
      { text: "a".repeat(30) },
      { text: "===" },
      { text: "===", wrapped: true },
    ]),
  );
  mount(
    defineComponent({
      setup() {
        search = useTerminalSearch(term, ref(false), { probe });
        return () => h("div");
      },
    }),
  );
  return { search, term };
}

async function regexSearch(probe: Probe, query = "x+") {
  const ctx = setup(probe);
  await ctx.search.show();
  ctx.search.options.value = { ...ctx.search.options.value, regex: true };
  ctx.search.query.value = query;
  await vi.advanceTimersByTimeAsync(400);
  await flushPromises();
  return ctx;
}

function verdicts(...list: Verdict[]) {
  return vi.fn(async () => list.shift() ?? RegexVerdict.Ok);
}

beforeEach(() => {
  addons.length = 0;
  addonShape.hook = true;
  writeListeners.clear();
  vi.useFakeTimers();
});
afterEach(() => vi.useRealTimers());

describe("terminal search", () => {
  it("never hands a pattern the probe found too slow to the addon", async () => {
    const probe = verdicts(RegexVerdict.Slow);
    const { search, term } = await regexSearch(probe, "(a+)+$");

    expect(probe).toHaveBeenCalledWith(
      {
        pattern: "(a+)+$",
        flags: "gi",
        lines: ["a".repeat(30), "======"],
      },
      expect.any(AbortSignal),
    );
    expect(addons[0].findNext).not.toHaveBeenCalled();
    expect(search.error.value).toBe("Pattern too slow");
    expect(term.value!.clearSelection).toHaveBeenCalled();
  });

  it("waits for typing to pause before probing a regex", async () => {
    const probe = verdicts();
    const { search } = setup(probe);
    await search.show();
    search.options.value = { ...search.options.value, regex: true };
    for (const query of ["e", "er", "err"]) {
      search.query.value = query;
      await vi.advanceTimersByTimeAsync(50);
    }
    expect(probe).not.toHaveBeenCalled();
    // The last count no longer applies while the search waits.
    expect(search.probing.value).toBe(true);

    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();
    expect(probe).toHaveBeenCalledTimes(1);
    expect(addons[0].findNext).toHaveBeenLastCalledWith(
      "err",
      expect.objectContaining({ regex: true, incremental: true }),
    );
    expect(search.error.value).toBeNull();
    expect(search.probing.value).toBe(false);
  });

  it("steps through regex matches without probing again until output changes", async () => {
    const probe = verdicts(RegexVerdict.Ok, RegexVerdict.Slow);
    const { search } = await regexSearch(probe);
    expect(addons[0].findNext).toHaveBeenCalledTimes(1);

    search.next();
    await flushPromises();
    expect(probe).toHaveBeenCalledTimes(1);
    expect(addons[0].findNext).toHaveBeenCalledTimes(2);
    expect(search.probing.value).toBe(false);

    written();
    search.next();
    await flushPromises();
    expect(probe).toHaveBeenCalledTimes(2);
    expect(addons[0].findNext).toHaveBeenCalledTimes(2);
    expect(search.error.value).toBe("Pattern too slow");
  });

  it("never lets output re-run a regex search unprobed", async () => {
    const probe = verdicts(RegexVerdict.Ok, RegexVerdict.Slow);
    const { search } = await regexSearch(probe);

    outputArrives();
    await vi.advanceTimersByTimeAsync(300);
    await flushPromises();

    expect(addons[0].ownRefresh).not.toHaveBeenCalled();
    expect(probe).toHaveBeenCalledTimes(2);
    expect(addons[0].findPrevious).not.toHaveBeenCalled();
    expect(search.error.value).toBe("Pattern too slow");
  });

  it("re-highlights after output once the probe passes, without scrolling", async () => {
    const probe = verdicts();
    await regexSearch(probe);

    outputArrives();
    await vi.advanceTimersByTimeAsync(300);
    await flushPromises();

    expect(probe).toHaveBeenCalledTimes(2);
    expect(addons[0].findPrevious).toHaveBeenCalledWith(
      "x+",
      expect.objectContaining({ regex: true, incremental: true }),
      { noScroll: true },
    );
  });

  it("probes again when output arrives while a probe runs", async () => {
    const probe = vi.fn(async () => {
      if (probe.mock.calls.length === 1) written();
      return RegexVerdict.Ok;
    });
    await regexSearch(probe);

    expect(probe).toHaveBeenCalledTimes(2);
    expect(addons[0].findNext).toHaveBeenCalledTimes(1);
  });

  it("kills a probe that a newer pattern supersedes", async () => {
    const signals: AbortSignal[] = [];
    const probe = vi.fn(
      (_scan: RegexScan, signal: AbortSignal) =>
        new Promise<Verdict>((resolve) => {
          signals.push(signal);
          signal.addEventListener("abort", () =>
            resolve(RegexVerdict.Cancelled),
          );
        }),
    );
    const { search } = await regexSearch(probe);
    search.query.value = "y+";
    await flushPromises();

    expect(signals[0].aborted).toBe(true);
    expect(search.error.value).toBeNull();
  });

  it("searches plain text at once without probing", async () => {
    const probe = verdicts();
    const { search } = setup(probe);
    await search.show();
    search.query.value = "(a+)+$";
    await flushPromises();

    expect(probe).not.toHaveBeenCalled();
    expect(addons[0].findNext).toHaveBeenCalledWith(
      "(a+)+$",
      expect.objectContaining({ regex: false }),
    );
  });

  it("leaves plain-text refreshes after output to the addon", async () => {
    const probe = verdicts();
    const { search } = setup(probe);
    await search.show();
    search.query.value = "x";
    await flushPromises();

    outputArrives();
    expect(addons[0].ownRefresh).toHaveBeenCalledTimes(1);
    expect(probe).not.toHaveBeenCalled();
  });

  it("searches regex undecorated, with one warning, when the addon has no refresh hook", async () => {
    addonShape.hook = false;
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const probe = verdicts();
    const { search } = await regexSearch(probe);

    expect(addons[0].findNext).toHaveBeenCalledWith(
      "x+",
      expect.objectContaining({ regex: true, decorations: undefined }),
    );
    search.options.value = { ...search.options.value, regex: false };
    search.query.value = "y";
    await flushPromises();
    expect(addons[0].findNext).toHaveBeenLastCalledWith(
      "y",
      expect.objectContaining({ decorations: expect.any(Object) }),
    );

    search.hide();
    addons.length = 0;
    await regexSearch(probe);
    expect(warn).toHaveBeenCalledTimes(1);
    warn.mockRestore();
  });
});
