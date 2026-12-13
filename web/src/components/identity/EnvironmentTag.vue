<script setup lang="ts">
import { computed } from "vue";
import Tag from "primevue/tag";
import { environmentMeta } from "./environment";

const props = defineProps<{
  environment: string;
  size?: "xs" | "sm";
}>();

const meta = computed(() => environmentMeta(props.environment));
</script>

<template>
  <Tag
    v-if="meta"
    :severity="meta.severity"
    :value="meta.short"
    :title="`${meta.label} environment`"
    class="shrink-0 tracking-wide"
    :class="size === 'xs' ? 'px-1! py-0! text-[10px]! leading-4' : ''"
  />
</template>
