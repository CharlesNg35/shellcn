<script setup lang="ts">
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

defineProps<{
  customized: boolean;
  // One card has nothing to arrange against.
  arrangeable: boolean;
}>();
const arranging = defineModel<boolean>("arranging", { required: true });
const emit = defineEmits<{ reset: [] }>();
</script>

<template>
  <div
    class="mb-2 flex flex-wrap items-center justify-end gap-2"
    data-test="dashboard-toolbar"
  >
    <slot />
    <Button
      v-if="arranging && customized"
      type="button"
      size="small"
      severity="secondary"
      text
      label="Reset layout"
      data-test="dashboard-reset"
      @click="emit('reset')"
    >
      <template #icon>
        <AppIcon :icon="{ type: 'lucide', value: 'rotate-ccw' }" :size="14" />
      </template>
    </Button>
    <Button
      v-if="arrangeable"
      type="button"
      size="small"
      :severity="arranging ? undefined : 'secondary'"
      :text="!arranging"
      :label="arranging ? 'Done' : 'Arrange'"
      :aria-pressed="arranging"
      :title="arranging ? 'Finish arranging' : 'Move and resize panels'"
      data-test="dashboard-arrange"
      @click="arranging = !arranging"
    >
      <template #icon>
        <AppIcon
          :icon="{ type: 'lucide', value: arranging ? 'check' : 'layout-grid' }"
          :size="14"
        />
      </template>
    </Button>
  </div>
</template>
