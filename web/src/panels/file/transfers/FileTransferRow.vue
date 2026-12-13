<script setup lang="ts">
import { computed } from "vue";
import Button from "primevue/button";
import ProgressBar from "primevue/progressbar";
import AppIcon from "@/components/AppIcon.vue";
import { formatBytes } from "../fileTypes";
import { isActive, TransferState, type Transfer } from "./types";

const props = defineProps<{ transfer: Transfer }>();
const emit = defineEmits<{
  cancel: [];
  retry: [];
  replace: [];
  keepBoth: [];
  remove: [];
}>();

const t = computed(() => props.transfer);
const VERBS = {
  upload: "Upload",
  download: "Download",
  copy: "Copy",
  move: "Move",
} as const;
const ICONS = {
  upload: "upload",
  download: "download",
  copy: "copy",
  move: "folder-input",
} as const;
const verb = computed(() => VERBS[t.value.kind]);
const percent = computed(() =>
  t.value.size > 0
    ? Math.min(100, Math.round((t.value.loaded / t.value.size) * 100))
    : 0,
);

const detail = computed(() => {
  const x = t.value;
  switch (x.state) {
    case TransferState.Queued:
      return "Waiting";
    case TransferState.Running:
      if (x.kind === "copy" || x.kind === "move")
        return [
          formatBytes(x.loaded),
          x.files ? `${x.files} ${x.files === 1 ? "file" : "files"}` : "",
          x.current ?? "",
        ]
          .filter(Boolean)
          .join(" · ");
      return x.size > 0
        ? `${formatBytes(x.loaded)} of ${formatBytes(x.size)}`
        : formatBytes(x.loaded);
    case TransferState.Processing:
      return "Finishing on the server…";
    case TransferState.Conflict:
      return x.error ?? "A file with this name already exists";
    case TransferState.Failed:
      return x.error ?? "Failed";
    case TransferState.Cancelled:
      return "Cancelled";
    case TransferState.Done:
      return x.handedOff
        ? "Handed to the browser's downloads"
        : formatBytes(x.size);
  }
  return "";
});

const icon = computed(() => {
  switch (t.value.state) {
    case TransferState.Done:
      return {
        value: "circle-check",
        tone: "text-green-600 dark:text-green-400",
      };
    case TransferState.Failed:
      return { value: "circle-alert", tone: "text-red-600 dark:text-red-400" };
    case TransferState.Conflict:
      return {
        value: "triangle-alert",
        tone: "text-amber-600 dark:text-amber-400",
      };
    case TransferState.Cancelled:
      return { value: "circle-slash", tone: "text-surface-400" };
    default:
      return {
        value: ICONS[t.value.kind],
        tone: "text-primary-600 dark:text-primary-300",
      };
  }
});

const canRetry = computed(
  () =>
    (t.value.state === TransferState.Failed ||
      t.value.state === TransferState.Cancelled) &&
    !t.value.fatal,
);
</script>

<template>
  <li
    class="flex items-center gap-2 px-3"
    :aria-label="`${verb} ${t.name}: ${detail}`"
  >
    <AppIcon
      :icon="{ type: 'lucide', value: icon.value }"
      :size="15"
      class="shrink-0"
      :class="icon.tone"
    />
    <div class="min-w-0 flex-1">
      <div class="flex items-baseline gap-2">
        <span
          class="min-w-0 flex-1 truncate text-xs font-medium text-surface-700 dark:text-surface-200"
          :title="`${t.dir} · ${t.name}`"
          >{{ t.name }}</span
        >
        <span
          class="max-w-[50%] shrink-0 truncate text-[11px] text-surface-500 tabular-nums dark:text-surface-400"
          :class="
            t.state === TransferState.Failed
              ? 'text-red-600 dark:text-red-400'
              : ''
          "
          :title="detail"
          >{{ detail }}</span
        >
      </div>
      <ProgressBar
        v-if="isActive(t)"
        class="mt-1 h-1"
        :mode="
          t.state === TransferState.Processing ||
          (t.state === TransferState.Running && t.size === 0)
            ? 'indeterminate'
            : 'determinate'
        "
        :value="percent"
        :show-value="false"
        :aria-label="`${verb} progress for ${t.name}`"
      />
    </div>
    <Button
      v-if="t.state === TransferState.Conflict"
      type="button"
      size="small"
      text
      severity="warn"
      label="Replace"
      :aria-label="`Replace the existing ${t.name}`"
      @click="emit('replace')"
    />
    <Button
      v-if="t.state === TransferState.Conflict && t.keepBoth"
      type="button"
      size="small"
      text
      severity="secondary"
      label="Keep both"
      :aria-label="`Keep the existing ${t.name} and add the new one under a numbered name`"
      @click="emit('keepBoth')"
    />
    <Button
      v-if="canRetry"
      type="button"
      size="small"
      text
      severity="secondary"
      :aria-label="`Retry ${verb.toLowerCase()} of ${t.name}`"
      title="Retry"
      @click="emit('retry')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'rotate-ccw' }" :size="14" />
    </Button>
    <Button
      v-if="isActive(t) && t.state !== TransferState.Processing"
      type="button"
      size="small"
      text
      severity="secondary"
      :aria-label="`Cancel ${verb.toLowerCase()} of ${t.name}`"
      title="Cancel"
      @click="emit('cancel')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'x' }" :size="14" />
    </Button>
    <Button
      v-else-if="!isActive(t)"
      type="button"
      size="small"
      text
      severity="secondary"
      :aria-label="`Remove ${t.name} from the list`"
      title="Remove from list"
      @click="emit('remove')"
    >
      <AppIcon :icon="{ type: 'lucide', value: 'trash' }" :size="14" />
    </Button>
  </li>
</template>
