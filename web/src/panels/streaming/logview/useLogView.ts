import { computed, shallowRef, watch, type Ref } from "vue";
import type { LogMatcher } from "./logMatcher";
import { lineOrder, type LogLine } from "./logLine";

function firstIndexAfter(lines: LogLine[], order: number): number {
  let lo = 0;
  let hi = lines.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (lineOrder(lines[mid]) <= order) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

// The rows the viewer shows. While following it tracks the buffer and only
// matches lines added since the last update, so a filter costs O(new lines)
// per frame. While paused it holds the snapshot taken when following stopped,
// so rows don't slide under the reader as the buffer rolls.
export function useLogView(
  lines: Ref<LogLine[]>,
  matcher: Ref<LogMatcher>,
  following: Ref<boolean>,
) {
  const visible = shallowRef<LogLine[]>([]);
  const snapshot = shallowRef<LogLine[] | null>(null);
  // Order of the newest line already matched. Lines the buffer shifted after
  // a late insert get new order numbers above it, so they are re-matched along
  // with the new ones, and the rows before them are kept as they were.
  let lastOrder = -1;
  let appliedMatcher: LogMatcher | null = null;

  const source = computed(() => snapshot.value ?? lines.value);

  function rebuild(src: LogLine[]): void {
    const m = matcher.value;
    visible.value = m.active ? src.filter(m.test) : src;
    lastOrder = src.length ? lineOrder(src[src.length - 1]) : -1;
    appliedMatcher = m;
  }

  function update(src: LogLine[]): void {
    const m = matcher.value;
    if (m !== appliedMatcher || !m.active) {
      rebuild(src);
      return;
    }
    const start = firstIndexAfter(src, lastOrder);
    const prev = visible.value;
    // Shifted rows already shown now carry orders above lastOrder too.
    const kept = firstIndexAfter(prev, lastOrder);
    const oldest = src.length ? lineOrder(src[0]) : Infinity;
    let drop = 0;
    while (drop < kept && lineOrder(prev[drop]) < oldest) drop += 1;
    const added: LogLine[] = [];
    for (let i = start; i < src.length; i += 1) {
      if (m.test(src[i])) added.push(src[i]);
    }
    if (drop || added.length || kept < prev.length) {
      visible.value = prev.slice(drop, kept).concat(added);
    }
    if (src.length) lastOrder = lineOrder(src[src.length - 1]);
    else visible.value = [];
  }

  watch(lines, (all) => {
    if (!all.length && snapshot.value) snapshot.value = [];
  });
  watch(source, update, { immediate: true });
  watch(matcher, () => rebuild(source.value));

  watch(
    following,
    (on) => {
      if (on) snapshot.value = null;
      else snapshot.value = lines.value;
      rebuild(source.value);
    },
    { immediate: false },
  );

  const newLines = computed(() => {
    const snap = snapshot.value;
    const all = lines.value;
    if (!snap || !all.length) return 0;
    const last = snap.length ? lineOrder(snap[snap.length - 1]) : -1;
    return Math.max(0, lineOrder(all[all.length - 1]) - last);
  });

  return { visible, newLines };
}
