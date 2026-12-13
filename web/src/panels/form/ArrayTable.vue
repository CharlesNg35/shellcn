<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef } from "vue";
import Button from "primevue/button";
import {
  FieldType,
  type Field,
  type ResourceIdentity,
  type Row,
} from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import FormField from "./FormField.vue";
import { isVisible } from "./condition";
import { childPath, itemPath } from "./formContext";
import { midSentence } from "./layout";

// ArrayTable draws an array of objects as one row per item with its fields in
// columns, the way a database tool edits table columns. Each control keeps its
// own (visually hidden) label; the header is for sighted users.
const props = defineProps<{
  fields: Field[];
  items: unknown[];
  keys: (string | number)[];
  path: string;
  rowLabel: string;
  canRemove: boolean;
  connectionId?: string;
  resource?: ResourceIdentity | null;
  record?: Row | null;
}>();
const emit = defineEmits<{
  update: [index: number, key: string, value: unknown];
  remove: [index: number];
  move: [from: number, to: number];
}>();

// Column order matters (CREATE TABLE), so rows can move with their row
// actions or Alt+Up/Down; focus follows the moved row and a live region says
// where it went.
const table = useTemplateRef<HTMLElement>("table");
const announcement = ref("");

function focusables(row: number, cell: string): HTMLElement[] {
  const scope = table.value?.querySelector(
    `[data-row="${row}"] [data-cell="${cell}"]`,
  );
  return [
    ...(scope?.querySelectorAll<HTMLElement>(
      "input:not([type=hidden]), textarea, button, [tabindex]:not([tabindex='-1'])",
    ) ?? []),
  ].filter((el) => !(el as HTMLButtonElement).disabled);
}

async function move(from: number, to: number, cell: string): Promise<void> {
  if (to < 0 || to >= props.items.length) return;
  emit("move", from, to);
  announcement.value = `${props.rowLabel} ${from + 1} moved to position ${to + 1} of ${props.items.length}.`;
  await nextTick();
  // At the top or bottom the pressed button is disabled; its twin takes focus.
  const target =
    focusables(to, cell)[0] ??
    focusables(to, cell === "up" ? "down" : "up")[0] ??
    focusables(to, "actions")[0];
  target?.focus();
}

function onKeydown(event: KeyboardEvent, index: number): void {
  if (!event.altKey || (event.key !== "ArrowUp" && event.key !== "ArrowDown"))
    return;
  const target = event.target as HTMLElement;
  // Comboboxes open their popup on Alt+Down; leave them their keys.
  if (event.defaultPrevented || target.closest("[role=combobox]")) return;
  event.preventDefault();
  const cell =
    target.closest<HTMLElement>("[data-cell]")?.dataset.cell ?? "actions";
  void move(index, index + (event.key === "ArrowUp" ? -1 : 1), cell);
}

const narrow = new Set<string>([FieldType.Toggle]);
const columns = computed(() =>
  [
    ...props.fields.map((f) =>
      narrow.has(f.type)
        ? "minmax(3.75rem, auto)"
        : f.type === FieldType.Number || f.type === FieldType.Stepper
          ? "minmax(5rem, 0.6fr)"
          : "minmax(8rem, 1fr)",
    ),
    "auto",
  ].join(" "),
);

function values(item: unknown): Record<string, unknown> {
  return (item ?? {}) as Record<string, unknown>;
}
</script>

<template>
  <div
    class="min-w-0 overflow-x-auto rounded-md border border-surface-200 dark:border-surface-800"
  >
    <span class="sr-only" aria-live="polite">{{ announcement }}</span>
    <div
      ref="table"
      class="min-w-0"
      :style="{ display: 'grid', gridTemplateColumns: columns }"
    >
      <div
        v-for="f in fields"
        :key="f.key"
        aria-hidden="true"
        class="border-b border-surface-200 bg-surface-50 px-2 py-1.5 text-xs leading-tight font-medium text-surface-600 dark:border-surface-800 dark:bg-surface-900 dark:text-surface-300"
        :class="narrow.has(f.type) ? 'text-center' : ''"
        :title="f.help"
      >
        {{ f.label }}<span v-if="f.required" class="text-rose-500"> *</span>
      </div>
      <div
        aria-hidden="true"
        class="border-b border-surface-200 bg-surface-50 dark:border-surface-800 dark:bg-surface-900"
      />

      <div
        v-for="(item, index) in items"
        :key="keys[index]"
        role="group"
        :aria-label="`${rowLabel} ${index + 1}`"
        :aria-keyshortcuts="
          items.length > 1 ? 'Alt+ArrowUp Alt+ArrowDown' : undefined
        "
        class="contents"
        data-test="array-table-row"
        :data-row="index"
        @keydown="onKeydown($event, index)"
      >
        <div
          v-for="f in fields"
          :key="f.key"
          :data-cell="f.key"
          class="flex min-w-0 items-start border-b border-surface-100 px-1.5 py-1.5 dark:border-surface-800/60"
          :class="narrow.has(f.type) ? 'justify-center pt-2.5' : ''"
        >
          <FormField
            v-if="isVisible(f.visibleWhen, values(item))"
            :class="narrow.has(f.type) ? '' : 'w-full'"
            :field="f"
            :path="childPath(itemPath(path, index), f.key)"
            :model-value="values(item)[f.key]"
            :connection-id="connectionId"
            :resource="resource"
            :record="record"
            compact
            :label-context="`${midSentence(rowLabel)} ${index + 1}`"
            @update:model-value="emit('update', index, f.key, $event)"
          />
        </div>
        <div
          class="flex items-start justify-center gap-0.5 border-b border-surface-100 px-1 py-1.5 dark:border-surface-800/60"
          data-cell="actions"
        >
          <span data-cell="up" class="contents">
            <Button
              type="button"
              severity="secondary"
              variant="text"
              size="small"
              :disabled="index === 0"
              :aria-label="`Move ${rowLabel} ${index + 1} up`"
              title="Move up (Alt+↑)"
              @click="move(index, index - 1, 'up')"
            >
              <template #icon>
                <AppIcon
                  :icon="{ type: 'lucide', value: 'arrow-up' }"
                  :size="15"
                />
              </template>
            </Button>
          </span>
          <span data-cell="down" class="contents">
            <Button
              type="button"
              severity="secondary"
              variant="text"
              size="small"
              :disabled="index === items.length - 1"
              :aria-label="`Move ${rowLabel} ${index + 1} down`"
              title="Move down (Alt+↓)"
              @click="move(index, index + 1, 'down')"
            >
              <template #icon>
                <AppIcon
                  :icon="{ type: 'lucide', value: 'arrow-down' }"
                  :size="15"
                />
              </template>
            </Button>
          </span>
          <Button
            type="button"
            severity="danger"
            variant="text"
            size="small"
            :disabled="!canRemove"
            :aria-label="`Remove ${rowLabel} ${index + 1}`"
            @click="emit('remove', index)"
          >
            <template #icon>
              <AppIcon
                :icon="{ type: 'lucide', value: 'trash-2' }"
                :size="15"
              />
            </template>
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
