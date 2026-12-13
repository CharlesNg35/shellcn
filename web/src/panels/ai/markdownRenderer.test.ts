import { describe, expect, it } from "vitest";
import {
  createIncrementalMarkdown,
  hasLinkReferences,
  renderMarkdown,
} from "./markdownRenderer";

const DOC = [
  "# Overview",
  "Intro paragraph with **bold** and a link https://example.com.",
  "",
  "Setext heading",
  "==============",
  "",
  "- tight one",
  "- tight two",
  "",
  "1. loose one",
  "",
  "2. loose two",
  "",
  "   continued paragraph inside item two",
  "",
  "```ts",
  "const a = 1;",
  "",
  "",
  "function f() {",
  "  return a;",
  "}",
  "```",
  "After the fence.",
  "",
  "~~~",
  "tilde fence",
  "",
  "~~~",
  "",
  "> quoted line",
  "lazy continuation",
  "",
  "> second quote",
  "",
  "| a | b |",
  "| --- | --- |",
  "| 1 | 2 |",
  "",
  "***",
  "",
  "    indented code",
  "",
  "    more indented code",
  "",
  "Final paragraph <img src=x onerror=alert(1)> end.",
].join("\n");

function joined(blocks: { html: string }[]): string {
  return blocks.map((b) => b.html).join("");
}

function streamIn(doc: string, step: number): void {
  const renderer = createIncrementalMarkdown();
  for (let end = step; end < doc.length + step; end += step) {
    const prefix = doc.slice(0, end);
    expect(joined(renderer.update(prefix)), `prefix ${end}`).toBe(
      renderMarkdown(prefix),
    );
  }
}

describe("renderMarkdown links", () => {
  it("links schemed URLs but leaves bare file names as text", () => {
    const html = renderMarkdown("Edit config.md, then open https://x.test");
    expect(html).toContain('<a href="https://x.test">');
    expect(html).not.toContain('href="http://config.md"');
  });
});

describe("hasLinkReferences", () => {
  it("detects reference definitions but not inline links or code", () => {
    expect(hasLinkReferences("See [a][1].\n\n[1]: https://x.test")).toBe(true);
    expect(hasLinkReferences("See [a](https://x.test).")).toBe(false);
    expect(hasLinkReferences("```\n[1]: https://x.test\n```")).toBe(false);
  });
});

describe("incremental markdown", () => {
  it("matches a full render at every prefix, char by char", () => {
    streamIn(DOC, 1);
  });

  it("matches a full render with multi-char chunks", () => {
    streamIn(DOC, 7);
  });

  it("does not split an open code fence on blank lines", () => {
    const renderer = createIncrementalMarkdown();
    const blocks = renderer.update("intro\n\n```\nline\n\n\nmore");
    expect(blocks).toHaveLength(2);
    expect(blocks[1].html).toContain("line\n\n\nmore");
  });

  it("freezes settled blocks so they keep their key and html", () => {
    const renderer = createIncrementalMarkdown();
    const first = renderer.update("para one\n\npara two\n");
    const second = renderer.update("para one\n\npara two grows\n\nthree\n");
    expect(first[0]).toBe(second[0]);
    expect(second.map((b) => b.key)).toEqual([0, 1, 2]);
  });

  it("starts over when the source is replaced", () => {
    const renderer = createIncrementalMarkdown();
    renderer.update("alpha\n\nbeta");
    expect(joined(renderer.update("gamma"))).toBe(renderMarkdown("gamma"));
  });

  it("sanitizes every block", () => {
    const renderer = createIncrementalMarkdown();
    const html = joined(
      renderer.update("[x](javascript:alert(1))\n\n<script>1</script>\n\nok"),
    );
    expect(html).not.toContain('href="javascript');
    expect(html).not.toContain("<script");
  });
});
