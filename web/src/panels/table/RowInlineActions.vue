<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import type { Action, Row } from "@/types/projection";
import {
  actionTone,
  isActionEnabled,
  isActionShown,
} from "../shared/actionRules";

const props = defineProps<{
  actions: Action[];
  row: Row;
  busyId: string | null;
}>();

const emit = defineEmits<{ run: [action: Action] }>();

const shown = computed(() =>
  props.actions.filter((a) => isActionShown(a, 1, [props.row])),
);
</script>

<template>
  <div class="flex items-center justify-end gap-1">
    <Button
      v-for="action in shown"
      :key="action.id"
      type="button"
      size="small"
      :label="action.label"
      :severity="actionTone(action).severity"
      :variant="actionTone(action).variant"
      :disabled="!isActionEnabled(action, [row]) || busyId === action.id"
      data-test="row-inline-action"
      @click.stop="emit('run', action)"
    >
      <template v-if="action.icon" #icon>
        <AppIcon
          :icon="action.icon"
          :size="14"
          :loading="busyId === action.id"
        />
      </template>
    </Button>
  </div>
</template>
