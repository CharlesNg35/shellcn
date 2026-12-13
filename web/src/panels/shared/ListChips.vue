<script setup lang="ts">
import { computed } from "vue";
import Tag from "primevue/tag";
import EmptyValue from "./EmptyValue.vue";
import { listText } from "./listValue";

const props = defineProps<{
  items: readonly string[];
  // max shows the first items and a "+N" chip naming the rest.
  max?: number;
}>();

const shown = computed(() =>
  props.max ? props.items.slice(0, props.max) : props.items,
);
const rest = computed(() => props.items.slice(shown.value.length));
</script>

<template>
  <EmptyValue v-if="!items.length" />
  <span
    v-else
    class="flex min-w-0 items-center gap-1"
    :class="max ? 'overflow-hidden' : 'flex-wrap'"
    :title="listText(items)"
    data-list-chips
  >
    <Tag
      v-for="(item, i) in shown"
      :key="i"
      rounded
      severity="secondary"
      :value="item"
    />
    <Tag
      v-if="rest.length"
      rounded
      severity="secondary"
      :value="`+${rest.length}`"
      :aria-label="`${rest.length} more: ${listText(rest)}`"
    />
  </span>
</template>
