<script setup lang="ts">
import { computed, useTemplateRef } from "vue";
import MultiSelect from "primevue/multiselect";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import type { ColumnLayout } from "./useColumnLayout";

const props = defineProps<{
  layout: ColumnLayout;
  // iconOnly drops the label (kept as tooltip); collapsed keeps only the
  // overlay, opened through open() from a host's "more" menu and anchored
  // over the element this sits in.
  iconOnly?: boolean;
  collapsed?: boolean;
}>();

const select = useTemplateRef<InstanceType<typeof MultiSelect>>("select");

function open(): void {
  (select.value as unknown as { show: (focus?: boolean) => void })?.show(true);
}

defineExpose({ open });

const options = computed(() =>
  props.layout.ordered.value.map((c) => ({
    value: c.key,
    label: c.label || c.key,
  })),
);
const selected = computed({
  get: () => props.layout.visible.value.map((c) => c.key),
  set: (keys: string[]) => props.layout.setVisible(keys),
});
const hiddenCount = computed(
  () => options.value.length - selected.value.length,
);
</script>

<template>
  <MultiSelect
    ref="select"
    v-model="selected"
    v-tooltip.bottom="iconOnly && !collapsed ? 'Columns' : undefined"
    :options="options"
    option-label="label"
    option-value="value"
    :filter="options.length > 8"
    filter-placeholder="Find column"
    :show-toggle-all="options.length > 1"
    aria-label="Choose visible columns"
    data-test="column-chooser"
    :tabindex="collapsed ? -1 : undefined"
    :aria-hidden="collapsed || undefined"
    scroll-height="20rem"
    :pt="{
      root: collapsed
        ? 'pointer-events-none absolute inset-0 opacity-0'
        : 'inline-flex h-8 w-auto items-center rounded-md border border-surface-300 bg-surface-0 text-sm hover:border-surface-400 dark:border-surface-700 dark:bg-surface-950',
      label:
        'flex items-center gap-1.5 px-2 text-xs font-medium text-surface-600 dark:text-surface-300',
      dropdown: 'shrink-0 pr-2 text-muted-color',
    }"
  >
    <template #value>
      <AppIcon :icon="{ type: 'lucide', value: 'columns-3' }" :size="14" />
      <span v-if="!iconOnly">Columns</span>
      <span
        v-if="hiddenCount"
        class="rounded bg-surface-100 px-1 text-[11px] text-muted-color tabular-nums dark:bg-surface-800"
        >{{ selected.length }}/{{ options.length }}</span
      >
    </template>
    <template #dropdownicon>
      <AppIcon :icon="{ type: 'lucide', value: 'chevron-down' }" :size="14" />
    </template>
    <template #footer>
      <div
        class="flex items-center justify-between gap-2 border-t border-surface-200 px-2 py-1.5 dark:border-surface-800"
      >
        <span class="text-[11px] text-muted-color"
          >Drag headers to reorder</span
        >
        <Button
          type="button"
          size="small"
          variant="text"
          severity="secondary"
          label="Autofit all columns"
          data-test="column-autofit-all"
          @click="layout.autoFitAll()"
        />
        <Button
          type="button"
          size="small"
          variant="text"
          severity="secondary"
          label="Reset layout"
          :disabled="!layout.customized.value"
          data-test="column-layout-reset"
          @click="layout.reset()"
        />
      </div>
    </template>
  </MultiSelect>
</template>
