<script setup lang="ts">
import { toRef } from "vue";
import { useIncrementalMarkdown } from "./useIncrementalMarkdown";
import { useCodeCopy } from "./useCodeCopy";

// Keep markdown dependencies in the lazy AI chunk.
const props = withDefaults(
  defineProps<{ source: string; streaming?: boolean }>(),
  { streaming: false },
);

const { blocks } = useIncrementalMarkdown(
  toRef(props, "source"),
  toRef(props, "streaming"),
);
const { onClick } = useCodeCopy();
</script>

<template>
  <!-- Sanitized: markdown-it html:false + DOMPurify before render. Settled
       blocks keep their element; only the streaming tail is re-rendered. -->
  <!-- Delegated: the only click targets inside are native code-copy buttons. -->
  <div class="ai-markdown text-sm leading-relaxed" @click="onClick">
    <!-- eslint-disable-next-line vue/no-v-html -->
    <div v-for="b in blocks" :key="b.key" class="contents" v-html="b.html" />
  </div>
</template>

<!-- Global (not scoped): markdown HTML is injected via v-html, so scoped
     `:deep()` rules combined with `:global(.dark)` don't reliably compile to a
     working dark selector. Everything is namespaced under `.ai-markdown`, and
     dark mode uses the same plain `.dark .ai-markdown …` pattern as style.css.
     Surface tokens are one non-flipping scale (0 = light … 950 = dark). -->
<style>
.ai-markdown {
  max-width: 100%;
  min-width: 0;
  overflow-wrap: break-word;
  color: var(--p-surface-800);
}
.dark .ai-markdown {
  color: var(--p-surface-100);
}
.ai-markdown > :first-child > :first-child {
  margin-top: 0;
}
.ai-markdown > :last-child > :last-child {
  margin-bottom: 0;
}
.ai-markdown p {
  margin: 0.35rem 0;
}
.ai-markdown a {
  color: var(--p-primary-600);
  text-decoration: underline;
  overflow-wrap: anywhere;
}
.dark .ai-markdown a {
  color: var(--p-primary-400);
}

/* Tailwind preflight strips heading sizes/margins; restore a compact scale so
   markdown structure stays legible inside the bubble. */
.ai-markdown h1,
.ai-markdown h2,
.ai-markdown h3,
.ai-markdown h4,
.ai-markdown h5,
.ai-markdown h6 {
  margin: 0.75rem 0 0.35rem;
  font-weight: 600;
  line-height: 1.3;
}
.ai-markdown h1 {
  font-size: 1.3em;
}
.ai-markdown h2 {
  font-size: 1.2em;
}
.ai-markdown h3 {
  font-size: 1.1em;
}
.ai-markdown h4,
.ai-markdown h5,
.ai-markdown h6 {
  font-size: 1em;
}
.ai-markdown ul,
.ai-markdown ol {
  margin: 0.35rem 0;
  padding-left: 1.25rem;
  list-style: revert;
}
.ai-markdown blockquote {
  margin: 0.5rem 0;
  padding: 0.1rem 0.75rem;
  border-left: 3px solid var(--p-surface-300);
  color: var(--p-surface-500);
}
.dark .ai-markdown blockquote {
  border-left-color: var(--p-surface-600);
  color: var(--p-surface-400);
}
.ai-markdown hr {
  margin: 0.75rem 0;
  border: 0;
  border-top: 1px solid var(--p-surface-200);
}
.dark .ai-markdown hr {
  border-top-color: var(--p-surface-700);
}

.ai-markdown code {
  font-size: 0.85em;
  overflow-wrap: break-word;
  white-space: break-spaces;
}
.ai-markdown :not(pre) > code {
  border-radius: 0.25rem;
  padding: 0.1em 0.35em;
  background: var(--p-surface-100);
}
.dark .ai-markdown :not(pre) > code {
  background: var(--p-surface-800);
}
.ai-markdown pre {
  max-width: 100%;
  overflow-x: auto;
  border-radius: 0.5rem;
  padding: 0.75rem;
  margin: 0.5rem 0;
  background: var(--p-surface-100);
}
.dark .ai-markdown pre {
  background: var(--p-surface-800);
}
.ai-markdown .ai-code {
  position: relative;
}
.ai-markdown .ai-code-copy {
  position: absolute;
  top: 0.375rem;
  right: 0.375rem;
  border: 1px solid var(--p-surface-300);
  border-radius: 0.375rem;
  padding: 0.125rem 0.5rem;
  font-size: 0.75rem;
  line-height: 1.25rem;
  color: var(--p-surface-600);
  background: var(--p-surface-0);
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s ease;
}
.dark .ai-markdown .ai-code-copy {
  border-color: var(--p-surface-600);
  color: var(--p-surface-200);
  background: var(--p-surface-900);
}
.ai-markdown .ai-code:hover .ai-code-copy,
.ai-markdown .ai-code-copy:focus-visible {
  opacity: 1;
}
.ai-markdown .ai-code-copy:focus-visible {
  outline: 2px solid var(--p-primary-color);
  outline-offset: 2px;
}
@media (hover: none) {
  .ai-markdown .ai-code-copy {
    opacity: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .ai-markdown .ai-code-copy {
    transition: none;
  }
}
.ai-markdown pre code {
  overflow-wrap: normal;
  white-space: pre;
  word-break: normal;
  padding: 0;
  background: transparent;
}

/* Wrapper scrolls only when a wide table can't fit; no per-column sizing — works
   for any shape. */
.ai-markdown .ai-markdown-table {
  width: 100%;
  max-width: 100%;
  margin: 0.5rem 0;
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  scrollbar-color: var(--shell-scrollbar-thumb) transparent;
  scrollbar-width: thin;
}
.ai-markdown .ai-markdown-table:hover {
  scrollbar-color: var(--shell-scrollbar-thumb-hover) transparent;
}
.ai-markdown .ai-markdown-table::-webkit-scrollbar {
  width: 0.5rem;
  height: 0.5rem;
}
.ai-markdown .ai-markdown-table::-webkit-scrollbar-track {
  background: transparent;
}
.ai-markdown .ai-markdown-table::-webkit-scrollbar-thumb {
  border-radius: 9999px;
  background-color: var(--shell-scrollbar-thumb);
}
.ai-markdown .ai-markdown-table:hover::-webkit-scrollbar-thumb {
  background-color: var(--shell-scrollbar-thumb-hover);
}
.ai-markdown table {
  border-collapse: collapse;
  width: 100%;
  font-size: 0.8125rem;
}
/* overflow-wrap: break-word breaks an over-long token only when it can't fit,
   and (unlike the deprecated word-break: break-word / overflow-wrap: anywhere)
   keeps the column's min-content at the longest word — so identifier columns
   stay wide enough to read, and the wrapper scrolls only when truly needed. */
.ai-markdown th,
.ai-markdown td {
  border: 1px solid var(--p-surface-200);
  padding: 0.375rem 0.625rem;
  overflow-wrap: break-word;
  vertical-align: top;
  color: var(--p-surface-800);
}
.dark .ai-markdown th,
.dark .ai-markdown td {
  border-color: var(--p-surface-700);
  color: var(--p-surface-100);
}
.ai-markdown th {
  background: var(--p-surface-100);
  font-weight: 600;
  text-align: left;
}
.dark .ai-markdown th {
  background: var(--p-surface-800);
}
</style>
