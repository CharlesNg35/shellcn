<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Column from "primevue/column";
import DataTable from "primevue/datatable";
import AppIcon from "@/components/AppIcon.vue";
import CodeTextEditor from "../shared/CodeTextEditor.vue";
import { hottest, planRows, planValue, type PlanRow } from "./planRows";
import type { QueryPlan } from "./queryResults";

// A plan is a tree with per-node numbers; it renders as an indented table
// (the styled DataTable) rather than a TreeTable, with a toggle per subtree.
const props = defineProps<{ plan: QueryPlan }>();

const collapsed = ref(new Set<string>());
const showRaw = ref(false);
const rows = computed(() => planRows(props.plan, collapsed.value));
const max = computed(() => hottest(props.plan));
const lead = computed(() => props.plan.columns.find((c) => c.numeric));

function toggle(row: PlanRow): void {
  const next = new Set(collapsed.value);
  if (next.has(row.id)) next.delete(row.id);
  else next.add(row.id);
  collapsed.value = next;
}

function share(row: PlanRow): number {
  const key = lead.value?.key;
  if (!key) return 0;
  const v = row.node.values?.[key];
  const top = max.value[key];
  return typeof v === "number" && top > 0 ? Math.min(1, v / top) : 0;
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col" data-test="query-plan">
    <div
      class="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-b border-surface-200 px-3 py-1.5 text-xs text-muted-color dark:border-surface-800"
    >
      <span class="font-medium text-surface-700 dark:text-surface-200">{{
        plan.analyze ? "Measured plan (EXPLAIN ANALYZE)" : "Estimated plan"
      }}</span>
      <span v-for="m in plan.summary ?? []" :key="m.label">
        {{ m.label }}: <span class="font-mono">{{ m.value }}</span>
      </span>
      <Button
        v-if="plan.raw"
        type="button"
        size="small"
        text
        severity="secondary"
        class="ml-auto"
        :label="showRaw ? 'Plan tree' : 'Raw plan'"
        @click="showRaw = !showRaw"
      />
    </div>
    <CodeTextEditor
      v-if="showRaw"
      :value="plan.raw ?? ''"
      :language="plan.raw?.trimStart().startsWith('[') ? 'json' : 'plaintext'"
      readonly
      aria-label="Raw query plan"
      class="min-h-0 flex-1"
    />
    <DataTable
      v-else
      :value="rows"
      data-key="id"
      size="small"
      scrollable
      scroll-height="flex"
      aria-label="Query plan"
      class="min-h-0 flex-1 text-xs"
    >
      <Column header="Operation">
        <template #body="{ data }">
          <div
            class="flex min-w-0 items-start gap-1"
            :style="{ paddingLeft: `${(data as PlanRow).depth * 16}px` }"
          >
            <Button
              v-if="(data as PlanRow).hasChildren"
              type="button"
              text
              rounded
              size="small"
              severity="secondary"
              class="!h-5 !w-5 shrink-0 !p-0"
              :aria-label="
                collapsed.has((data as PlanRow).id)
                  ? 'Expand step'
                  : 'Collapse step'
              "
              :aria-expanded="!collapsed.has((data as PlanRow).id)"
              @click="toggle(data as PlanRow)"
            >
              <AppIcon
                :icon="{
                  type: 'lucide',
                  value: collapsed.has((data as PlanRow).id)
                    ? 'chevron-right'
                    : 'chevron-down',
                }"
                :size="12"
              />
            </Button>
            <span v-else class="inline-block w-5 shrink-0" />
            <span class="min-w-0">
              <span
                class="font-medium text-surface-800 dark:text-surface-100"
                data-test="query-plan-node"
                >{{ (data as PlanRow).node.title }}</span
              >
              <span
                v-for="(d, i) in (data as PlanRow).node.detail ?? []"
                :key="i"
                class="block font-mono text-[11px] break-all text-muted-color"
                >{{ d }}</span
              >
            </span>
          </div>
        </template>
      </Column>
      <Column
        v-for="col in plan.columns"
        :key="col.key"
        :header="col.label"
        :pt="{
          headerCell: { class: col.numeric ? 'text-right' : '' },
          bodyCell: { class: col.numeric ? 'text-right' : '' },
        }"
      >
        <template #body="{ data }">
          <span class="font-mono tabular-nums">{{
            planValue(data as PlanRow, col)
          }}</span>
          <span
            v-if="col.key === lead?.key && share(data as PlanRow) > 0"
            class="mt-0.5 ml-auto block h-1 rounded bg-amber-500/70"
            :style="{ width: `${Math.max(4, share(data as PlanRow) * 100)}%` }"
            aria-hidden="true"
          />
        </template>
      </Column>
    </DataTable>
  </div>
</template>
