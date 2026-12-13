<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import DataTable from "primevue/datatable";
import Column from "primevue/column";
import Tag from "primevue/tag";
import AppIcon from "@/components/AppIcon.vue";
import { formatSpanMs } from "./traceFormat";
import { isErrorSpan, type SpanRow } from "./traceTree";

const props = defineProps<{
  row: SpanRow;
  service: string;
  traceStart: number;
}>();

defineEmits<{ close: [] }>();

const tags = computed(() =>
  Object.entries(props.row.span.tags ?? {}).map(([key, value]) => ({
    key,
    value: typeof value === "object" ? JSON.stringify(value) : String(value),
  })),
);

const linkNote = computed(() => {
  switch (props.row.link) {
    case "orphan":
      return "Parent span is not part of this trace.";
    case "cycle":
      return "Parent chain loops back to this span.";
    default:
      return "";
  }
});
</script>

<template>
  <aside
    class="min-h-0 overflow-auto border-l border-surface-200 p-4 dark:border-surface-800"
    aria-label="Span details"
  >
    <div class="flex items-start justify-between gap-2">
      <p class="text-xs text-muted-color uppercase">{{ service }}</p>
      <Button
        type="button"
        severity="secondary"
        variant="text"
        size="small"
        aria-label="Close span details"
        @click="$emit('close')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
      </Button>
    </div>
    <h3
      class="mt-1 font-semibold wrap-break-word text-surface-900 dark:text-surface-0"
    >
      {{ row.span.name }}
    </h3>
    <div class="mt-2 flex flex-wrap gap-2">
      <Tag
        v-if="row.span.status"
        :severity="isErrorSpan(row.span) ? 'danger' : 'secondary'"
        :value="String(row.span.status)"
      />
      <Tag v-if="linkNote" severity="warn" :value="row.link" />
    </div>
    <p v-if="linkNote" class="mt-2 text-xs text-amber-600 dark:text-amber-400">
      {{ linkNote }}
    </p>
    <dl class="mt-4 space-y-2 text-sm">
      <div>
        <dt class="text-muted-color">Span ID</dt>
        <dd class="font-mono text-xs wrap-break-word">{{ row.span.id }}</dd>
      </div>
      <div v-if="row.span.parentId">
        <dt class="text-muted-color">Parent</dt>
        <dd class="font-mono text-xs wrap-break-word">
          {{ row.span.parentId }}
        </dd>
      </div>
      <div>
        <dt class="text-muted-color">Start</dt>
        <dd>+{{ formatSpanMs(row.start - traceStart) }}</dd>
      </div>
      <div>
        <dt class="text-muted-color">Duration</dt>
        <dd>{{ formatSpanMs(row.duration) }}</dd>
      </div>
      <div v-if="row.childCount">
        <dt class="text-muted-color">Child spans</dt>
        <dd>{{ row.childCount }}</dd>
      </div>
    </dl>
    <DataTable
      v-if="tags.length"
      :value="tags"
      class="mt-4"
      scrollable
      scroll-height="16rem"
    >
      <Column field="key" header="Tag" style="width: 40%" />
      <Column header="Value">
        <template #body="{ data }">
          <span class="wrap-break-word">{{ data.value }}</span>
        </template>
      </Column>
    </DataTable>
  </aside>
</template>
