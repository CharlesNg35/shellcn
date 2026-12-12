import { onBeforeUnmount, ref, watch, type Ref, type ShallowRef } from "vue";
import type { IDisposable, Terminal } from "@xterm/xterm";
import type { SearchAddon } from "@xterm/addon-search";
import { searchDecorations } from "./themes";

export interface SearchMatches {
  current: number;
  total: number;
}

// Scrollback search over xterm's SearchAddon, loaded on first use. Results are
// re-highlighted when the theme flips so decorations always match the palette.
export function useTerminalSearch(
  term: ShallowRef<Terminal | null>,
  dark: Ref<boolean>,
) {
  const open = ref(false);
  const query = ref("");
  const caseSensitive = ref(false);
  const matches = ref<SearchMatches>({ current: 0, total: 0 });
  let addon: SearchAddon | null = null;
  let owner: Terminal | null = null;
  let resultsSub: IDisposable | null = null;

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

  function find(forward: boolean, incremental = false): void {
    if (!addon) return;
    if (!query.value) {
      addon.clearDecorations();
      matches.value = { current: 0, total: 0 };
      return;
    }
    const opts = {
      decorations: searchDecorations(dark.value),
      caseSensitive: caseSensitive.value,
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
    open.value = false;
    query.value = "";
    addon?.clearDecorations();
    matches.value = { current: 0, total: 0 };
  }

  watch([query, caseSensitive], () => {
    if (open.value) find(true, true);
  });
  watch(dark, () => {
    if (open.value && query.value) find(true, true);
  });
  onBeforeUnmount(() => {
    resultsSub?.dispose();
    resultsSub = null;
    addon = null;
    owner = null;
  });

  return {
    open,
    query,
    caseSensitive,
    matches,
    show,
    hide,
    next: () => find(true),
    previous: () => find(false),
    preload: ensureAddon,
  };
}
