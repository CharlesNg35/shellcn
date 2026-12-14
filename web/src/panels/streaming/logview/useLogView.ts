import { computed, shallowRef, watch, type Ref } from "vue";
import type { LogMatcher } from "./logMatcher";
import type { LogLine } from "./logLine";

function firstIndexAfter(lines: LogLine[], id: number): number {
  let lo = 0;
  let hi = lines.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (lines[mid].id <= id) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

// The rows the viewer shows. While following it tracks the buffer and only
// matches lines added since the last update, so a filter costs O(new lines)
// per frame. While paused it holds the snapshot taken when following stopped,
// so rows don't slide under the reader as the buffer rolls. `received` counts
// the buffer's arrivals, which is what "N new lines" reports.
export function useLogView(
  lines: Ref<LogLine[]>,
  matcher: Ref<LogMatcher>,
  following: Ref<boolean>,
  received: Ref<number>,
) {
  const visible = shallowRef<LogLine[]>([]);
  const snapshot = shallowRef<LogLine[] | null>(null);
  let receivedAtPause = 0;
  let lastId = -1;
  let lastLine: LogLine | undefined;
  let appliedMatcher: LogMatcher | null = null;

  const source = computed(() => snapshot.value ?? lines.value);

  function rebuild(src: LogLine[]): void {
    const m = matcher.value;
    visible.value = m.active ? src.filter(m.test) : src;
    lastLine = src[src.length - 1];
    lastId = lastLine?.id ?? -1;
    appliedMatcher = m;
  }

  function update(src: LogLine[]): void {
    const m = matcher.value;
    if (m !== appliedMatcher || !m.active) {
      rebuild(src);
      return;
    }
    const start = firstIndexAfter(src, lastId);
    // The buffer re-issues its tail when late lines are merged in by time.
    if (lastLine && src[start - 1] !== lastLine) {
      rebuild(src);
      return;
    }
    const prev = visible.value;
    const oldest = src.length ? src[0].id : Infinity;
    let drop = 0;
    while (drop < prev.length && prev[drop].id < oldest) drop += 1;
    const added: LogLine[] = [];
    for (let i = start; i < src.length; i += 1) {
      if (m.test(src[i])) added.push(src[i]);
    }
    if (drop || added.length) {
      visible.value = drop
        ? prev.slice(drop).concat(added)
        : prev.concat(added);
    }
    if (src.length) {
      lastLine = src[src.length - 1];
      lastId = lastLine.id;
    } else visible.value = [];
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
      else {
        snapshot.value = lines.value;
        receivedAtPause = received.value;
      }
      rebuild(source.value);
    },
    { immediate: false },
  );

  const newLines = computed(() => {
    if (!snapshot.value || !lines.value.length) return 0;
    return Math.max(0, received.value - receivedAtPause);
  });

  return { visible, newLines };
}
