<script setup lang="ts">
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import { computed, useTemplateRef } from "vue";
import { useElementSize } from "@vueuse/core";
import AppIcon from "@/components/AppIcon.vue";

defineProps<{
  count: number;
  allSelected: boolean;
  someSelected: boolean;
  canMove: boolean;
  canCopy: boolean;
  canChmod: boolean;
  canArchive: boolean;
  canDelete: boolean;
  busy: boolean;
  // The other pane's folder in dual-pane mode.
  peerPath?: string;
}>();

const emit = defineEmits<{
  "toggle-all": [];
  clear: [];
  move: [];
  copy: [];
  "move-to-peer": [];
  "copy-to-peer": [];
  chmod: [];
  archive: [];
  delete: [];
}>();

// A half-width pane gets small buttons so the bar stays one or two rows.
const bar = useTemplateRef<HTMLElement>("bar");
const { width } = useElementSize(bar);
const compact = computed(() => width.value > 0 && width.value < 760);
</script>

<template>
  <div
    ref="bar"
    class="flex flex-wrap items-center gap-2 border-b border-primary-200 bg-primary-50/70 px-3 py-2 dark:border-primary-800 dark:bg-primary-950/40"
    role="region"
    aria-label="Selection actions"
  >
    <span class="flex items-center gap-2 pl-0.5">
      <Checkbox
        :model-value="allSelected"
        :indeterminate="someSelected && !allSelected"
        binary
        aria-label="Select all items"
        @update:model-value="emit('toggle-all')"
      />
    </span>
    <span
      class="text-sm font-medium text-primary-700 dark:text-primary-200"
      aria-live="polite"
    >
      {{ count }} selected
    </span>

    <span
      class="mx-0.5 h-5 w-px bg-primary-200 dark:bg-primary-800"
      aria-hidden="true"
    />

    <Button
      v-if="canArchive"
      :size="compact ? 'small' : undefined"
      type="button"
      severity="secondary"
      :class="compact ? 'h-7' : 'h-9'"
      :disabled="busy"
      title="Download selected as zip"
      @click="emit('archive')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'file-archive' }" :size="15" />
      Download zip
    </Button>
    <Button
      v-if="canMove"
      :size="compact ? 'small' : undefined"
      type="button"
      severity="secondary"
      :class="compact ? 'h-7' : 'h-9'"
      :disabled="busy"
      title="Move selected items"
      @click="emit('move')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'folder-input' }" :size="15" />
      Move
    </Button>
    <Button
      v-if="canCopy"
      :size="compact ? 'small' : undefined"
      type="button"
      severity="secondary"
      :class="compact ? 'h-7' : 'h-9'"
      :disabled="busy"
      title="Copy selected items"
      @click="emit('copy')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'copy' }" :size="15" />
      Copy
    </Button>
    <template v-if="peerPath">
      <Button
        v-if="canCopy"
        v-tooltip.bottom="`Copy to ${peerPath}`"
        :size="compact ? 'small' : undefined"
        type="button"
        severity="secondary"
        :class="compact ? 'h-7' : 'h-9'"
        :disabled="busy"
        @click="emit('copy-to-peer')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'copy-plus' }" :size="15" />
        Copy to other pane
      </Button>
      <Button
        v-if="canMove"
        v-tooltip.bottom="`Move to ${peerPath}`"
        :size="compact ? 'small' : undefined"
        type="button"
        severity="secondary"
        :class="compact ? 'h-7' : 'h-9'"
        :disabled="busy"
        @click="emit('move-to-peer')"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'arrow-right-left' }"
          :size="15"
        />
        Move to other pane
      </Button>
    </template>
    <Button
      v-if="canChmod"
      :size="compact ? 'small' : undefined"
      type="button"
      severity="secondary"
      :class="compact ? 'h-7' : 'h-9'"
      :disabled="busy"
      title="Change permissions of selected items"
      @click="emit('chmod')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'shield' }" :size="15" />
      Permissions
    </Button>
    <Button
      v-if="canDelete"
      :size="compact ? 'small' : undefined"
      type="button"
      severity="danger"
      outlined
      :class="compact ? 'h-7' : 'h-9'"
      :disabled="busy"
      title="Delete selected items"
      @click="emit('delete')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'trash-2' }" :size="15" />
      Delete
    </Button>

    <Button
      :size="compact ? 'small' : undefined"
      type="button"
      severity="secondary"
      text
      :class="['ml-auto', compact ? 'h-7' : 'h-9']"
      :disabled="busy"
      title="Clear selection"
      @click="emit('clear')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="15" />
      Clear
    </Button>
  </div>
</template>
