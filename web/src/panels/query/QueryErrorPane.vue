<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

const props = defineProps<{
  message: string;
  statement?: string;
  statementNumber?: number;
  located?: boolean;
}>();

const emit = defineEmits<{ locate: [] }>();

// Driver messages often carry a code suffix such as "(SQLSTATE 42P01)"; it is
// kept, but shown apart from the sentence people read.
const parts = computed(() => {
  const match = /^(.*?)\s*(\((?:SQLSTATE|errno)[^)]*\))\s*$/s.exec(
    props.message,
  );
  return match
    ? { text: match[1], code: match[2] }
    : { text: props.message, code: "" };
});

async function copy(): Promise<void> {
  await navigator.clipboard?.writeText(props.message);
}
</script>

<template>
  <div
    role="alert"
    data-test="query-error-pane"
    class="min-h-0 flex-1 overflow-auto px-4 py-3"
  >
    <div
      class="flex items-start gap-3 rounded-md border border-red-200 bg-red-50 p-3 dark:border-red-900/60 dark:bg-red-950/40"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'circle-x' }"
        :size="18"
        class="mt-0.5 shrink-0 text-red-600 dark:text-red-400"
      />
      <div class="min-w-0 flex-1">
        <p
          class="text-xs font-semibold tracking-wide text-red-700 uppercase dark:text-red-300"
        >
          {{
            statementNumber
              ? `Statement ${statementNumber} failed`
              : "Query failed"
          }}
        </p>
        <p
          data-test="query-error-message"
          class="mt-1 font-mono text-[13px] leading-relaxed break-words whitespace-pre-wrap text-red-900 select-text dark:text-red-100"
        >
          {{ parts.text }}
        </p>
        <p
          v-if="parts.code"
          class="mt-1 font-mono text-[11px] text-red-700/80 dark:text-red-300/80"
        >
          {{ parts.code }}
        </p>
        <pre
          v-if="statement"
          class="mt-2 max-h-24 overflow-auto rounded bg-white/70 p-2 font-mono text-[11px] whitespace-pre-wrap text-surface-700 dark:bg-surface-950/60 dark:text-surface-300"
          >{{ statement }}</pre
        >
        <div class="mt-2 flex flex-wrap gap-2">
          <Button
            v-if="located"
            type="button"
            size="small"
            severity="danger"
            outlined
            data-test="query-error-locate"
            @click="emit('locate')"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'locate' }" :size="14" />
            Show in editor
          </Button>
          <Button
            type="button"
            size="small"
            severity="secondary"
            text
            @click="copy"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="14" />
            Copy message
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
