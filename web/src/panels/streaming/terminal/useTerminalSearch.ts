import {
  computed,
  onBeforeUnmount,
  ref,
  watch,
  type Ref,
  type ShallowRef,
} from "vue";
import { useDebounceFn } from "@vueuse/core";
import type { IDisposable, Terminal } from "@xterm/xterm";
import type { ISearchOptions, SearchAddon } from "@xterm/addon-search";
import { bufferLines } from "./bufferText";
import { probeRegex, RegexVerdict } from "./regexProbe";
import type { RegexScan } from "./regexScan";
import { searchDecorations } from "./themes";

export interface SearchMatches {
  current: number;
  total: number;
}

export interface SearchOptions {
  caseSensitive: boolean;
  wholeWord: boolean;
  regex: boolean;
}

export interface TerminalSearchDeps {
  probe?: (scan: RegexScan, signal: AbortSignal) => Promise<RegexVerdict>;
}

export const REGEX_TYPING_DELAY_MS = 300;
export const REGEX_REFRESH_DELAY_MS = 200;
export const REGEX_REFRESH_MAX_WAIT_MS = 1000;
// Output that keeps changing under a probe is re-probed this many times before
// the search waits for the next refresh instead.
const PROBE_ATTEMPTS = 3;

// The addon's own re-search after output takes a third argument it does not
// declare, which keeps the viewport where the user left it.
type RefreshSearch = (
  term: string,
  options: ISearchOptions,
  internal: { noScroll: boolean },
) => boolean;

function isValidPattern(query: string): boolean {
  try {
    new RegExp(query);
    return true;
  } catch {
    return false;
  }
}

function defaultProbe(
  scan: RegexScan,
  signal: AbortSignal,
): Promise<RegexVerdict> {
  return probeRegex(scan, undefined, undefined, signal);
}

// The addon re-runs its cached search on the main thread after every write and
// resize. A regex refresh must be probed first, so in regex mode that hook is
// routed through `regexRefresh` instead.
export function routeAddonRefreshes(
  addon: SearchAddon,
  useRegex: () => boolean,
  regexRefresh: () => void,
): boolean {
  const internal = addon as unknown as { _updateMatches?: () => void };
  const own = internal._updateMatches;
  if (typeof own !== "function") return false;
  internal._updateMatches = () => {
    if (useRegex()) regexRefresh();
    else own.call(addon);
  };
  return true;
}

let warnedUnrouted = false;

// Scrollback search over xterm's SearchAddon, loaded on first use. Results are
// re-highlighted when the theme flips so decorations always match the palette.
export function useTerminalSearch(
  term: ShallowRef<Terminal | null>,
  dark: Ref<boolean>,
  { probe = defaultProbe }: TerminalSearchDeps = {},
) {
  const open = ref(false);
  const query = ref("");
  const options = ref<SearchOptions>({
    caseSensitive: false,
    wholeWord: false,
    regex: false,
  });
  const invalid = computed(
    () => options.value.regex && !!query.value && !isValidPattern(query.value),
  );
  const slow = ref(false);
  const probing = ref(false);
  const error = computed(() => {
    if (invalid.value) return "Invalid pattern";
    return slow.value ? "Pattern too slow" : null;
  });
  const matches = ref<SearchMatches>({ current: 0, total: 0 });
  let addon: SearchAddon | null = null;
  let owner: Terminal | null = null;
  let subscriptions: IDisposable[] = [];
  let generation = 0;
  // Bumped on every write and resize: a verdict holds only for the buffer it
  // was reached on.
  let writes = 0;
  let verdict: { key: string; writes: number; ok: boolean } | null = null;
  let inFlight: AbortController | null = null;
  // Without the hook, the addon would re-run a regex unprobed after every write
  // whenever results are highlighted, so regex searches go undecorated.
  let routed = true;

  const regexActive = () =>
    open.value && options.value.regex && !!query.value && !invalid.value;
  const flags = () => (options.value.caseSensitive ? "g" : "gi");
  const patternKey = () => `${flags()}/${query.value}`;

  function searchOptions(incremental: boolean): ISearchOptions {
    return {
      ...options.value,
      decorations:
        routed || !options.value.regex
          ? searchDecorations(dark.value)
          : undefined,
      incremental,
    };
  }

  const refreshLater = useDebounceFn(
    () => void refreshRegex(),
    REGEX_REFRESH_DELAY_MS,
    { maxWait: REGEX_REFRESH_MAX_WAIT_MS },
  );

  async function ensureAddon(): Promise<SearchAddon | null> {
    const t = term.value;
    if (!t) return null;
    if (addon && owner === t) return addon;
    const { SearchAddon } = await import("@xterm/addon-search");
    if (term.value !== t) return null;
    for (const sub of subscriptions) sub.dispose();
    addon = new SearchAddon();
    owner = t;
    t.loadAddon(addon);
    routed = routeAddonRefreshes(
      addon,
      () => options.value.regex,
      refreshLater,
    );
    if (!routed && !warnedUnrouted) {
      warnedUnrouted = true;
      console.warn(
        "Terminal search: the search addon's refresh hook is missing, so regex matches are not highlighted.",
      );
    }
    const bump = () => (writes += 1);
    subscriptions = [
      t.onWriteParsed(bump),
      t.onResize(bump),
      addon.onDidChangeResults(({ resultIndex, resultCount }) => {
        matches.value = {
          current: resultIndex >= 0 ? resultIndex + 1 : 0,
          total: resultCount,
        };
      }),
    ];
    return addon;
  }

  function clearResults(): void {
    addon?.clearDecorations();
    // The last match stays selected otherwise, as if it still matched.
    term.value?.clearSelection();
    matches.value = { current: 0, total: 0 };
  }

  function cancelProbe(): void {
    inFlight?.abort();
    inFlight = null;
  }

  // Whether the pattern is known to finish in time on the buffer as it is now.
  // A verdict is reused until output changes; output that arrives while a probe
  // runs makes it probe again, since the new lines were never checked.
  async function safeNow(run: number, quiet: boolean): Promise<boolean> {
    const t = term.value;
    if (!t) return false;
    for (let attempt = 0; attempt < PROBE_ATTEMPTS; attempt += 1) {
      const key = patternKey();
      const seen = writes;
      if (verdict?.key === key && verdict.writes === seen) {
        slow.value = !verdict.ok;
        return verdict.ok;
      }
      cancelProbe();
      const controller = new AbortController();
      inFlight = controller;
      if (!quiet) probing.value = true;
      let result: RegexVerdict;
      try {
        result = await probe(
          { pattern: query.value, flags: flags(), lines: bufferLines(t) },
          controller.signal,
        );
      } finally {
        if (inFlight === controller) inFlight = null;
        if (run === generation) probing.value = false;
      }
      if (run !== generation || result === RegexVerdict.Cancelled) {
        return false;
      }
      verdict = { key, writes: seen, ok: result === RegexVerdict.Ok };
      slow.value = !verdict.ok;
      if (!verdict.ok) return false;
    }
    return false;
  }

  async function find(forward: boolean, incremental = false): Promise<void> {
    const run = ++generation;
    if (!addon) return;
    if (!query.value || invalid.value) {
      cancelProbe();
      slow.value = false;
      probing.value = false;
      clearResults();
      return;
    }
    if (options.value.regex) {
      const safe = await safeNow(run, false);
      if (run !== generation) return;
      probing.value = false;
      if (!safe) {
        if (slow.value) clearResults();
        return;
      }
    }
    if (forward) addon.findNext(query.value, searchOptions(incremental));
    else addon.findPrevious(query.value, searchOptions(incremental));
  }

  // Re-highlights a regex search after output, as the addon would, but only
  // once the probe has passed the buffer it is about to run on.
  async function refreshRegex(): Promise<void> {
    if (!addon || !regexActive() || inFlight) return;
    const run = generation;
    if (!(await safeNow(run, true))) {
      if (run === generation && slow.value) clearResults();
      return;
    }
    if (run !== generation || !regexActive()) return;
    addon.clearDecorations();
    (addon.findPrevious as RefreshSearch)(query.value, searchOptions(true), {
      noScroll: true,
    });
  }

  async function show(): Promise<boolean> {
    if (!(await ensureAddon())) return false;
    open.value = true;
    const selection = term.value?.getSelection();
    if (selection && !selection.includes("\n")) query.value = selection;
    return true;
  }

  function hide(): void {
    generation += 1;
    cancelProbe();
    verdict = null;
    open.value = false;
    query.value = "";
    slow.value = false;
    probing.value = false;
    addon?.clearDecorations();
    matches.value = { current: 0, total: 0 };
  }

  const findAfterTyping = useDebounceFn(() => {
    if (open.value) void find(true, true);
  }, REGEX_TYPING_DELAY_MS);

  watch([query, options], () => {
    if (!open.value) return;
    slow.value = false;
    if (regexActive()) {
      generation += 1;
      cancelProbe();
      probing.value = true;
      void findAfterTyping();
      return;
    }
    void find(true, true);
  });
  watch(dark, () => {
    if (open.value && query.value) void find(true, true);
  });
  onBeforeUnmount(() => {
    generation += 1;
    cancelProbe();
    for (const sub of subscriptions) sub.dispose();
    subscriptions = [];
    addon = null;
    owner = null;
  });

  return {
    open,
    query,
    options,
    invalid,
    error,
    probing,
    matches,
    show,
    hide,
    next: () => void find(true),
    previous: () => void find(false),
    preload: ensureAddon,
  };
}
