import MarkdownIt from "markdown-it";
import DOMPurify from "dompurify";
import hljs from "highlight.js/lib/common";
import type { RenderRule } from "markdown-it/lib/renderer.mjs";
import type Token from "markdown-it/lib/token.mjs";

function escapeHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

const md: MarkdownIt = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
  highlight(code: string, lang: string): string {
    if (lang && hljs.getLanguage(lang)) {
      try {
        return hljs.highlight(code, { language: lang }).value;
      } catch {
        /* fall through */
      }
    }
    return escapeHtml(code);
  },
});

const renderToken: RenderRule = (tokens, idx, options, _, self) =>
  self.renderToken(tokens, idx, options);

const renderTableOpen = md.renderer.rules.table_open || renderToken;
const renderTableClose = md.renderer.rules.table_close || renderToken;

md.renderer.rules.table_open = (tokens, idx, options, env, self) =>
  `<div class="ai-markdown-table">${renderTableOpen(tokens, idx, options, env, self)}`;

md.renderer.rules.table_close = (tokens, idx, options, env, self) =>
  `${renderTableClose(tokens, idx, options, env, self)}</div>`;

export const CODE_COPY_CLASS = "ai-code-copy";

// v-html content cannot host components, so code blocks carry a plain button
// that the markdown host handles through one delegated click listener.
function withCopyButton(rule: RenderRule): RenderRule {
  return (tokens, idx, options, env, self) =>
    `<div class="ai-code"><button type="button" class="${CODE_COPY_CLASS}" aria-label="Copy code">Copy</button>${rule(tokens, idx, options, env, self)}</div>`;
}

md.renderer.rules.fence = withCopyButton(
  md.renderer.rules.fence || renderToken,
);
md.renderer.rules.code_block = withCopyButton(
  md.renderer.rules.code_block || renderToken,
);

function sanitize(html: string): string {
  return DOMPurify.sanitize(html, { ADD_ATTR: ["class"] });
}

export function renderMarkdown(source: string): string {
  return sanitize(md.render(source || ""));
}

const REFERENCE_DEFINITION = /^ {0,3}\[[^\]\n]+\]:[ \t]*\S/m;

// Reference definitions apply to the whole document, so blocks rendered before
// the definition streamed in need one full render to resolve their links.
export function hasLinkReferences(source: string): boolean {
  if (!REFERENCE_DEFINITION.test(source)) return false;
  const env: { references?: Record<string, unknown> } = {};
  md.parse(source, env);
  return Object.keys(env.references ?? {}).length > 0;
}

export interface MarkdownBlock {
  key: number;
  html: string;
}

interface TopLevelBlock {
  tokens: Token[];
  startLine: number;
  endLine: number;
}

function topLevelBlocks(tokens: Token[]): TopLevelBlock[] {
  const blocks: TopLevelBlock[] = [];
  let start = 0;
  let depth = 0;
  for (let i = 0; i < tokens.length; i++) {
    depth += tokens[i].nesting;
    if (depth !== 0) continue;
    const head = tokens[start];
    const map = head.map ?? [0, 0];
    blocks.push({
      tokens: tokens.slice(start, i + 1),
      startLine: map[0],
      endLine: map[1],
    });
    start = i + 1;
  }
  return blocks;
}

function lineOffset(text: string, line: number): number {
  let offset = 0;
  for (let n = 0; n < line; n++) {
    const next = text.indexOf("\n", offset);
    if (next < 0) return text.length;
    offset = next + 1;
  }
  return offset;
}

function blankLineBetween(lines: string[], from: number, to: number): boolean {
  for (let i = Math.max(0, from - 1); i < to; i++) {
    if (lines[i]?.trim() === "") return true;
  }
  return false;
}

function selfClosing(head: Token): boolean {
  return (
    head.type === "fence" ||
    head.type === "hr" ||
    (head.type === "heading_open" && head.markup.startsWith("#"))
  );
}

/**
 * Renders a growing markdown document without re-rendering what is settled.
 * A top-level block is frozen once a later top-level block starts on a
 * complete line after a blank line (or right after a fence, rule or ATX
 * heading): CommonMark cannot reopen a block across that boundary, and lists
 * or quotes that do continue stay one token group, so its HTML never changes.
 * Only the unfrozen tail is parsed and rendered on each update.
 */
export function createIncrementalMarkdown() {
  let frozenText = "";
  let frozen: MarkdownBlock[] = [];
  let nextKey = 0;

  function reset(): void {
    frozenText = "";
    frozen = [];
    nextKey = 0;
  }

  function update(source: string): MarkdownBlock[] {
    if (!source.startsWith(frozenText)) reset();
    const tail = source.slice(frozenText.length);
    const env = {};
    const blocks = topLevelBlocks(md.parse(tail, env));
    const lines = tail.split("\n");
    const completeLines = lines.length - 1;
    let settled = 0;
    while (settled < blocks.length - 1) {
      const block = blocks[settled];
      const next = blocks[settled + 1];
      if (next.startLine >= completeLines) break;
      if (
        !selfClosing(block.tokens[0]) &&
        !blankLineBetween(lines, block.endLine, next.startLine)
      ) {
        break;
      }
      frozen.push({
        key: nextKey++,
        html: sanitize(md.renderer.render(block.tokens, md.options, env)),
      });
      settled++;
    }
    if (settled > 0) {
      frozenText += tail.slice(0, lineOffset(tail, blocks[settled].startLine));
    }
    const rest = blocks.slice(settled).flatMap((b) => b.tokens);
    if (!rest.length) return [...frozen];
    const html = sanitize(md.renderer.render(rest, md.options, env));
    return [...frozen, { key: nextKey, html }];
  }

  return { update, reset };
}
