import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, ref, shallowRef } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import type { Terminal } from "@xterm/xterm";
import { useTerminalSearch } from "./useTerminalSearch";
import { RegexVerdict, type RegexVerdict as Verdict } from "./regexProbe";
import type { RegexScan } from "./regexScan";

const addons = vi.hoisted(
  () => [] as Array<{ findNext: ReturnType<typeof vi.fn> }>,
);

vi.mock("@xterm/addon-search", () => ({
  SearchAddon: class {
    findNext = vi.fn();
    findPrevious = vi.fn();
    clearDecorations = vi.fn();
    onDidChangeResults = vi.fn(() => ({ dispose() {} }));
    constructor() {
      addons.push(this);
    }
  },
}));

function fakeTerminal(rows: Array<{ text: string; wrapped?: boolean }>) {
  return {
    loadAddon() {},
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

function setup(probe: (scan: RegexScan) => Promise<Verdict>) {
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

beforeEach(() => {
  addons.length = 0;
  vi.useFakeTimers();
});
afterEach(() => vi.useRealTimers());

describe("terminal search", () => {
  it("never hands a pattern the probe found too slow to the addon", async () => {
    const probe = vi.fn(async () => RegexVerdict.Slow);
    const { search, term } = setup(probe);
    await search.show();
    search.options.value = { ...search.options.value, regex: true };
    search.query.value = "(a+)+$";
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();

    expect(probe).toHaveBeenCalledWith({
      pattern: "(a+)+$",
      flags: "gi",
      lines: ["a".repeat(30), "======"],
    });
    expect(addons[0].findNext).not.toHaveBeenCalled();
    expect(search.error.value).toBe("Pattern too slow");
    expect(term.value!.clearSelection).toHaveBeenCalled();
  });

  it("waits for typing to pause before probing a regex", async () => {
    const probe = vi.fn(async () => RegexVerdict.Ok);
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
  });

  it("probes again before stepping to the next regex match", async () => {
    const verdicts: Verdict[] = [RegexVerdict.Ok, RegexVerdict.Slow];
    const probe = vi.fn(async () => verdicts.shift() ?? RegexVerdict.Ok);
    const { search } = setup(probe);
    await search.show();
    search.options.value = { ...search.options.value, regex: true };
    search.query.value = "x+";
    await vi.advanceTimersByTimeAsync(400);
    await flushPromises();
    expect(addons[0].findNext).toHaveBeenCalledTimes(1);

    search.next();
    await flushPromises();
    expect(addons[0].findNext).toHaveBeenCalledTimes(1);
    expect(search.error.value).toBe("Pattern too slow");
  });

  it("searches plain text at once without probing", async () => {
    const probe = vi.fn(async () => RegexVerdict.Ok);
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
});
