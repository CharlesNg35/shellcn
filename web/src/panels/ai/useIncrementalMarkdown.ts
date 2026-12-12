import { onScopeDispose, shallowRef, watch, type Ref } from "vue";
import {
  createIncrementalMarkdown,
  hasLinkReferences,
  renderMarkdown,
  type MarkdownBlock,
} from "./markdownRenderer";

export const STREAM_RENDER_INTERVAL_MS = 50;

export function useIncrementalMarkdown(
  source: Ref<string>,
  streaming: Ref<boolean>,
  interval = STREAM_RENDER_INTERVAL_MS,
) {
  const blocks = shallowRef<MarkdownBlock[]>([]);
  const incremental = createIncrementalMarkdown();
  let timer: ReturnType<typeof setTimeout> | null = null;
  let lastRender = Number.NEGATIVE_INFINITY;
  let streamed = false;

  function cancel(): void {
    if (timer) clearTimeout(timer);
    timer = null;
  }

  function renderStreaming(): void {
    cancel();
    streamed = true;
    lastRender = performance.now();
    blocks.value = incremental.update(source.value || "");
  }

  // A streamed answer finishes on the incremental path so settled blocks keep
  // their DOM (and any text selection) instead of one long full re-render.
  function renderFinal(): void {
    cancel();
    const text = source.value || "";
    if (streamed && !hasLinkReferences(text)) {
      blocks.value = incremental.update(text);
      return;
    }
    blocks.value = text ? [{ key: -1, html: renderMarkdown(text) }] : [];
  }

  function schedule(): void {
    if (timer) return;
    const wait = interval - (performance.now() - lastRender);
    if (wait <= 0) {
      renderStreaming();
      return;
    }
    timer = setTimeout(renderStreaming, wait);
  }

  watch(
    [source, streaming],
    ([, live]) => (live ? schedule() : renderFinal()),
    {
      immediate: true,
    },
  );
  onScopeDispose(cancel);

  return { blocks };
}
