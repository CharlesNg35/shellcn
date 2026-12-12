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
import type { SearchAddon } from "@xterm/addon-search";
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
  probe?: (scan: RegexScan) => Promise<RegexVerdict>;
}

export const REGEX_TYPING_DELAY_MS = 300;

function isValidPattern(query: string): boolean {
  try {
    new RegExp(query);
    return true;
  } catch {
    return false;
  }
}

// Wrapped rows are joined, as the addon matches across a soft wrap.
function bufferLines(t: Terminal): string[] {
  const buffer = t.buffer.active;
  const lines: string[] = [];
  for (let i = 0; i < buffer.length; i += 1) {
    const line = buffer.getLine(i);
    if (!line) continue;
    const text = line.translateToString(true);
    if (line.isWrapped && lines.length) lines[lines.length - 1] += text;
    else lines.push(text);
  }
  return lines;
}

// Scrollback search over xterm's SearchAddon, loaded on first use. Results are
// re-highlighted when the theme flips so decorations always match the palette.
export function useTerminalSearch(
  term: ShallowRef<Terminal | null>,
  dark: Ref<boolean>,
  { probe = probeRegex }: TerminalSearchDeps = {},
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
  let resultsSub: IDisposable | null = null;
  let generation = 0;

  async function ensureAddon(): Promise<SearchAddon | null> {
    const t = term.value;
    if (!t) return null;
    if (addon && owner === t) return addon;
    const { SearchAddon } = await import("@xterm/addon-search");
    if (term.value !== t) return null;
    resultsSub?.dispose();
    addon = new SearchAddon();
    owner = t;
    t.loadAddon(addon);
    resultsSub = addon.onDidChangeResults(({ resultIndex, resultCount }) => {
      matches.value = {
        current: resultIndex >= 0 ? resultIndex + 1 : 0,
        total: resultCount,
      };
    });
    return addon;
  }

  function clearResults(): void {
    addon?.clearDecorations();
    // The last match stays selected otherwise, as if it still matched.
    term.value?.clearSelection();
    matches.value = { current: 0, total: 0 };
  }

  // The buffer can change between steps, so every regex search is probed
  // against the scrollback it is about to run on.
  async function passesProbe(run: number): Promise<boolean> {
    const t = term.value;
    if (!options.value.regex || !t) return true;
    probing.value = true;
    try {
      const verdict = await probe({
        pattern: query.value,
        flags: options.value.caseSensitive ? "g" : "gi",
        lines: bufferLines(t),
      });
      if (run !== generation) return false;
      slow.value = verdict === RegexVerdict.Slow;
      return !slow.value;
    } finally {
      if (run === generation) probing.value = false;
    }
  }

  async function find(forward: boolean, incremental = false): Promise<void> {
    const run = ++generation;
    if (!addon) return;
    if (!query.value || invalid.value) {
      slow.value = false;
      probing.value = false;
      clearResults();
      return;
    }
    if (!(await passesProbe(run))) {
      if (run === generation) clearResults();
      return;
    }
    const opts = {
      ...options.value,
      decorations: searchDecorations(dark.value),
      incremental,
    };
    if (forward) addon.findNext(query.value, opts);
    else addon.findPrevious(query.value, opts);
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
    if (options.value.regex && query.value && !invalid.value) {
      generation += 1;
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
    resultsSub?.dispose();
    resultsSub = null;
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
