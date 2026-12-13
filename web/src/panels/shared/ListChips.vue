<script setup lang="ts">
import { computed } from "vue";
import Tag from "primevue/tag";
import EmptyValue from "./EmptyValue.vue";
import { listText } from "./listValue";

const props = defineProps<{
  items: readonly string[];
  // max shows the first items on one line and a "+N" chip for the rest, for
  // a table cell whose full value the row detail shows. Without it every
  // item shows in full, wrapped.
  max?: number;
}>();

const shown = computed(() =>
  props.max ? props.items.slice(0, props.max) : props.items,
);
const rest = computed(() => props.items.slice(shown.value.length));
const WRAP = { label: "whitespace-normal [overflow-wrap:anywhere]" };
</script>

<template>
  <EmptyValue v-if="!items.length" />
  <span
    v-else
    class="flex min-w-0 items-center gap-1"
    :class="max ? 'overflow-hidden' : 'flex-wrap'"
    :title="max ? listText(items) : undefined"
    data-list-chips
  >
    <Tag
      v-for="(item, i) in shown"
      :key="i"
      :rounded="Boolean(max)"
      severity="secondary"
      :value="item"
      :pt="max ? undefined : WRAP"
    />
    <Tag v-if="rest.length" rounded severity="secondary">
      <span aria-hidden="true">+{{ rest.length }}</span>
      <span class="sr-only">{{ rest.length }} more: {{ listText(rest) }}</span>
    </Tag>
  </span>
</template>
