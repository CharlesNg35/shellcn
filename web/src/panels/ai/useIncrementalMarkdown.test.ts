import { effectScope, nextTick, ref } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderMarkdown } from "./markdownRenderer";
import { useIncrementalMarkdown } from "./useIncrementalMarkdown";

function html(blocks: { html: string }[]): string {
  return blocks.map((b) => b.html).join("");
}

describe("useIncrementalMarkdown", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("resolves reference-style links once the streamed answer completes", async () => {
    const source = ref("See [docs][1].");
    const streaming = ref(true);
    const scope = effectScope();
    const { blocks } = scope.run(() =>
      useIncrementalMarkdown(source, streaming, 50),
    )!;
    source.value = "See [docs][1].\n\nMore text\n\n";
    vi.advanceTimersByTime(50);
    source.value += "[1]: https://example.com";
    vi.advanceTimersByTime(50);
    streaming.value = false;
    await nextTick();
    expect(html(blocks.value)).toBe(renderMarkdown(source.value));
    expect(html(blocks.value)).toContain('href="https://example.com"');
    scope.stop();
  });

  it("throttles renders while streaming and renders fully when done", async () => {
    const source = ref("first");
    const streaming = ref(true);
    const scope = effectScope();
    const { blocks } = scope.run(() =>
      useIncrementalMarkdown(source, streaming, 50),
    )!;
    expect(html(blocks.value)).toBe(renderMarkdown("first"));

    source.value = "first token";
    await nextTick();
    source.value = "first token more";
    await nextTick();
    expect(html(blocks.value)).toBe(renderMarkdown("first"));

    vi.advanceTimersByTime(50);
    expect(html(blocks.value)).toBe(renderMarkdown("first token more"));

    source.value = "first token more\n\n```\ncode";
    streaming.value = false;
    await nextTick();
    expect(html(blocks.value)).toBe(renderMarkdown(source.value));
    expect(blocks.value).toHaveLength(2);

    scope.stop();
  });

  it("renders a message that never streamed in one pass", () => {
    const scope = effectScope();
    const { blocks } = scope.run(() =>
      useIncrementalMarkdown(ref("a\n\nb\n\nc"), ref(false)),
    )!;
    expect(blocks.value).toHaveLength(1);
    expect(blocks.value[0].html).toBe(renderMarkdown("a\n\nb\n\nc"));
    scope.stop();
  });

  it("cancels a pending render when disposed", async () => {
    const source = ref("a");
    const streaming = ref(true);
    const scope = effectScope();
    const { blocks } = scope.run(() =>
      useIncrementalMarkdown(source, streaming, 50),
    )!;
    source.value = "ab";
    await nextTick();
    scope.stop();
    vi.advanceTimersByTime(100);
    expect(html(blocks.value)).toBe(renderMarkdown("a"));
    expect(vi.getTimerCount()).toBe(0);
  });
});
