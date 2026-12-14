<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import AppIcon from "@/components/AppIcon.vue";
import type { Action, Row } from "@/types/projection";
import { targetLabel } from "../shared/actionTarget";
import { targetOf } from "../shared/useActionRunner";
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

// Every row has the same button, so its name says which row it acts on.
function accessibleName(action: Action): string {
  const name = targetLabel(action, targetOf(props.row));
  return name ? `${action.label} ${name}` : action.label;
}
</script>

<template>
  <div class="flex items-center justify-end gap-1">
    <Button
      v-for="action in shown"
      :key="action.id"
      type="button"
      size="small"
      :label="action.label"
      :aria-label="accessibleName(action)"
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
