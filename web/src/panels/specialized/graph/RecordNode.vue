<script setup lang="ts">
import { computed, inject, ref, type Ref } from "vue";
import { Position } from "@xyflow/vue";
import AppIcon from "@/components/AppIcon.vue";
import {
  FIELD_ANCHOR,
  GRAPH_COMPACT,
  MAX_NODE_FIELDS,
  NODE_ANCHOR,
  ROW_H,
  fieldAnchorTop,
  fieldKeys,
  sourceHandleId,
  targetHandleId,
  type RecordNodeData,
} from "./model";

const props = defineProps<{
  id: string;
  data: RecordNodeData;
  selected?: boolean;
}>();

// Zoomed far out, field text is unreadable; drawing only the card keeps large
// diagrams responsive. Handles stay at their row offsets either way.
const compact = inject<Ref<boolean>>(GRAPH_COMPACT, ref(false));

const rows = computed(() =>
  props.data.fields.slice(0, MAX_NODE_FIELDS).map((f) => ({
    ...f,
    ...fieldKeys(f),
  })),
);
const hiddenFields = computed(
  () => props.data.fields.length - rows.value.length,
);
const bodyHeight = computed(
  () => (rows.value.length + (hiddenFields.value > 0 ? 1 : 0)) * ROW_H,
);

// Edges anchor to these by class and data attributes, which is all Vue Flow
// measures. The diagram is not connectable, so plain elements replace its
// Handle components and their per-handle listeners and edge watchers. The
// geometry must match recordHandles, which declares it before mounting.
interface Anchor {
  key: string;
  id?: string;
  type: "source" | "target";
  position: Position;
  top?: string;
}

const anchorBox = (side: number) => ({
  width: `${side}px`,
  height: `${side}px`,
});

const anchors = computed<Anchor[]>(() => {
  const index = new Map(rows.value.map((f, i) => [f.name, i]));
  const top = (name: string) => `${fieldAnchorTop(index.get(name)!)}px`;
  return [
    { key: "target", type: "target", position: Position.Left },
    { key: "source", type: "source", position: Position.Right },
    ...props.data.inFields.map((name) => ({
      key: `in:${name}`,
      id: targetHandleId(name),
      type: "target" as const,
      position: Position.Left,
      top: top(name),
    })),
    ...props.data.outFields.map((name) => ({
      key: `out:${name}`,
      id: sourceHandleId(name),
      type: "source" as const,
      position: Position.Right,
      top: top(name),
    })),
  ];
});
</script>

<template>
  <div
    class="record-node"
    :class="{
      'record-node-selected': selected,
      'record-node-compact': compact,
    }"
  >
    <div
      v-for="a in anchors"
      :key="a.key"
      class="vue-flow__handle nodrag nopan record-handle"
      :class="[`vue-flow__handle-${a.position}`, a.type]"
      :data-handleid="a.id"
      :data-nodeid="id"
      :data-handlepos="a.position"
      :style="
        a.top
          ? { top: a.top, ...anchorBox(FIELD_ANCHOR) }
          : anchorBox(NODE_ANCHOR)
      "
      aria-hidden="true"
    />
    <div class="record-head">
      <AppIcon
        v-if="!compact"
        :icon="{ type: 'lucide', value: 'table-2' }"
        :size="13"
        class="shrink-0 opacity-70"
      />
      <span class="truncate" :title="data.label">{{ data.label }}</span>
    </div>
    <div
      v-if="compact"
      class="record-body-compact"
      :style="{ height: `${bodyHeight}px` }"
    />
    <ul v-else class="record-fields">
      <li v-for="f in rows" :key="f.name" class="record-field">
        <span class="record-field-name">
          <span class="record-field-icon" aria-hidden="true">
            <AppIcon
              v-if="f.pk"
              :icon="{ type: 'lucide', value: 'key-round' }"
              :size="11"
              class="record-pk"
            />
            <AppIcon
              v-else-if="f.fk"
              :icon="{ type: 'lucide', value: 'link-2' }"
              :size="11"
              class="record-fk"
            />
          </span>
          <span
            class="truncate"
            :class="{ 'record-field-key': f.pk || f.fk }"
            :title="f.name"
            >{{ f.name }}</span
          >
          <span v-if="f.pk" class="sr-only">primary key</span>
          <span v-if="f.fk" class="sr-only">foreign key</span>
          <AppIcon
            v-if="f.pk && f.fk"
            :icon="{ type: 'lucide', value: 'link-2' }"
            :size="11"
            class="record-fk shrink-0"
            aria-hidden="true"
          />
        </span>
        <span class="record-field-type truncate" :title="f.type">{{
          f.type
        }}</span>
      </li>
      <li v-if="hiddenFields > 0" class="record-field record-field-more">
        +{{ hiddenFields }} more
      </li>
    </ul>
  </div>
</template>

<style scoped>
.record-node {
  position: relative;
  width: 240px;
  border: 1px solid var(--p-surface-300);
  border-radius: 8px;
  background: var(--p-surface-0);
  font-size: 12px;
  box-shadow: 0 1px 2px rgb(0 0 0 / 0.06);
}
.dark .record-node {
  border-color: var(--p-surface-700);
  background: var(--p-surface-900);
}
.record-node-selected,
.dark .record-node-selected {
  border-color: var(--p-primary-color);
  box-shadow: 0 0 0 2px
    color-mix(in srgb, var(--p-primary-color) 35%, transparent);
}
.record-head {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 10px;
  font-weight: 600;
  color: var(--p-surface-800);
  background: color-mix(
    in srgb,
    var(--p-primary-color) 10%,
    var(--p-surface-0)
  );
  border-bottom: 1px solid var(--p-surface-200);
  border-radius: 8px 8px 0 0;
}
.dark .record-head {
  color: var(--p-surface-50);
  background: color-mix(
    in srgb,
    var(--p-primary-color) 18%,
    var(--p-surface-900)
  );
  border-bottom-color: var(--p-surface-700);
}
.record-node-compact .record-head {
  font-size: 22px;
}
.record-body-compact {
  background: repeating-linear-gradient(
    to bottom,
    transparent 0 21px,
    var(--p-surface-200) 21px 22px
  );
}
.dark .record-body-compact {
  background: repeating-linear-gradient(
    to bottom,
    transparent 0 21px,
    var(--p-surface-800) 21px 22px
  );
}
.record-fields {
  list-style: none;
  margin: 0;
  padding: 0;
}
.record-field {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  height: 22px;
  padding: 0 10px;
  border-bottom: 1px solid var(--p-surface-100);
}
.dark .record-field {
  border-bottom-color: var(--p-surface-800);
}
.record-field:last-child {
  border-bottom: none;
}
.record-field-more {
  color: var(--p-text-muted-color);
  font-size: 11px;
}
.record-field-name {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  color: var(--p-surface-700);
}
.dark .record-field-name {
  color: var(--p-surface-200);
}
.record-field-icon {
  display: inline-flex;
  width: 12px;
  flex: none;
}
.record-field-key {
  font-weight: 600;
}
.record-pk {
  color: #d97706;
}
.record-fk {
  color: var(--p-primary-color);
}
.record-field-type {
  flex: 0 1 auto;
  max-width: 50%;
  color: var(--p-text-muted-color);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 10.5px;
}
.record-handle {
  min-width: 0;
  min-height: 0;
  background: var(--p-primary-color);
  border: none;
}
</style>
