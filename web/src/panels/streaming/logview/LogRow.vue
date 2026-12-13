<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import { ansiSegments, type AnsiSegment } from "./ansi";
import { highlight } from "./logMatcher";
import type { LogLine } from "./logLine";
import { looksLikeJson } from "./logJson";
import {
  formatLogTime,
  levelBadgeClass,
  levelLabel,
  levelRowClass,
  sourceClass,
} from "./logFormat";

const props = defineProps<{
  line: LogLine;
  wrap: boolean;
  timestamps: boolean;
  pattern: RegExp | null;
}>();
const emit = defineEmits<{ expand: [line: LogLine] }>();

const segments = computed(() => {
  const base: AnsiSegment[] =
    props.line.ansi && props.line.body
      ? ansiSegments(props.line.body)
      : [{ text: props.line.text }];
  return highlight(base, props.pattern);
});

const hidden = computed(() =>
  props.line.full ? props.line.full.length - props.line.text.length : 0,
);

const structured = computed(
  () => !hidden.value && looksLikeJson(props.line.text),
);

const time = computed(() =>
  props.line.ts !== undefined ? formatLogTime(props.line.ts) : "",
);

function segmentStyle(
  segment: AnsiSegment,
): Record<string, string> | undefined {
  if (!segment.fg && !segment.bg) return undefined;
  const style: Record<string, string> = {};
  if (segment.fg) style.color = segment.fg;
  if (segment.bg) style.backgroundColor = segment.bg;
  return style;
}

function segmentClass(segment: AnsiSegment): string[] {
  const out: string[] = [];
  if (segment.fgClass) out.push(segment.fgClass);
  if (segment.bgClass) out.push(segment.bgClass);
  if (segment.bold) out.push("font-bold");
  if (segment.dim) out.push("opacity-70");
  if (segment.italic) out.push("italic");
  if (segment.underline) out.push("underline");
  return out;
}
</script>

<template>
  <div
    v-if="line.system"
    class="flex items-center gap-2 px-2 text-surface-500 italic select-none dark:text-surface-400"
    data-test="log-system"
    role="note"
  >
    <span aria-hidden="true">──</span>{{ line.text
    }}<span aria-hidden="true">──</span>
  </div>
  <div
    v-else
    class="flex gap-2 border-l-2 border-l-transparent px-2"
    :class="[
      line.level ? levelRowClass[line.level] : '',
      wrap ? 'items-start' : 'w-max min-w-full',
    ]"
    :data-level="line.level"
    @dblclick="emit('expand', line)"
  >
    <span
      v-if="timestamps && line.ts !== undefined"
      class="shrink-0 text-surface-500 tabular-nums select-none dark:text-surface-400"
      :title="line.tsText"
      data-test="log-time"
      >{{ time }}</span
    >
    <span
      v-if="line.level"
      class="w-7 shrink-0 font-semibold select-none"
      :class="levelBadgeClass[line.level]"
      >{{ levelLabel[line.level] }}</span
    >
    <span
      v-if="line.source"
      class="shrink-0 font-medium"
      :class="sourceClass(line.source)"
      >[{{ line.source }}]</span
    >
    <span
      class="min-w-0"
      :class="wrap ? 'wrap-anywhere whitespace-pre-wrap' : 'whitespace-pre'"
      data-test="log-text"
      ><template v-for="(segment, i) in segments" :key="i"
        ><mark
          v-if="'match' in segment && segment.match"
          class="rounded-sm bg-yellow-300/80 text-inherit dark:bg-yellow-500/40"
          :class="segmentClass(segment)"
          :style="segmentStyle(segment)"
          >{{ segment.text }}</mark
        ><span
          v-else-if="segmentStyle(segment) || segmentClass(segment).length"
          :class="segmentClass(segment)"
          :style="segmentStyle(segment)"
          >{{ segment.text }}</span
        ><template v-else>{{ segment.text }}</template></template
      ><Button
        v-if="hidden"
        type="button"
        variant="link"
        size="small"
        class="ml-1 !p-0 align-baseline"
        :label="`… ${hidden.toLocaleString()} more characters`"
        title="Show the full line"
        data-test="log-expand"
        @click="emit('expand', line)" /><Button
        v-else-if="structured"
        type="button"
        variant="link"
        size="small"
        class="ml-2 !p-0 align-baseline text-xs"
        label="{ }"
        :aria-label="'Show the line as formatted JSON'"
        title="Show as formatted JSON"
        data-test="log-json-open"
        @click="emit('expand', line)"
    /></span>
  </div>
</template>
