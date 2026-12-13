<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";

const props = defineProps<{
  folder: string | null;
  remoteHost: string | null;
}>();
const following = defineModel<boolean>({ required: true });

const paused = computed(() => following.value && props.remoteHost !== null);
const tip = computed(() => {
  if (paused.value) return `The terminal is on ${props.remoteHost}`;
  const where = props.folder ? ` (${props.folder})` : "";
  return following.value
    ? `Files follows the terminal's folder${where}`
    : `Keep Files in the terminal's folder${where}`;
});
</script>

<template>
  <div class="flex items-center">
    <Button
      v-tooltip.bottom="tip"
      type="button"
      size="small"
      :severity="following ? 'primary' : 'secondary'"
      :outlined="!following"
      label="Follow terminal"
      :aria-pressed="following"
      data-test="follow-shell"
      @click="following = !following"
    >
      <template #icon>
        <AppIcon
          :icon="{ type: 'lucide', value: 'square-terminal' }"
          :size="15"
        />
      </template>
    </Button>
  </div>
</template>
