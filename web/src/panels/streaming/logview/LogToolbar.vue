<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Button from "primevue/button";
import IconField from "primevue/iconfield";
import InputIcon from "primevue/inputicon";
import InputText from "primevue/inputtext";
import Menu from "primevue/menu";
import SelectButton from "primevue/selectbutton";
import AppIcon from "@/components/AppIcon.vue";
import { segmentTextOption } from "@/primevue/preset";
import {
  searchFieldClass,
  searchIconLeftClass,
  searchInputClass,
} from "@/primevue/preset";
import { cn } from "@/utils/cn";
import { LOG_LEVELS, type LogLevel } from "./logLevel";
import { levelLabel } from "./logFormat";

const props = defineProps<{
  matchCount: number;
  totalCount: number;
  filtering: boolean;
  error: string | null;
  hasTimestamps: boolean;
}>();
const emit = defineEmits<{
  clear: [];
  download: [scope: "all" | "visible"];
  copy: [];
}>();

const text = defineModel<string>("text", { required: true });
const regex = defineModel<boolean>("regex", { required: true });
const caseSensitive = defineModel<boolean>("caseSensitive", {
  required: true,
});
const levels = defineModel<LogLevel[]>("levels", { required: true });
const timestamps = defineModel<boolean>("timestamps", { required: true });
const wrap = defineModel<boolean>("wrap", { required: true });
const following = defineModel<boolean>("following", { required: true });

const inputClass = cn(searchInputClass, "h-7 py-1 pl-8 pr-2 text-xs");
const levelOptions = LOG_LEVELS.map((level) => ({
  value: level,
  label: levelLabel[level],
  title: `Show ${level} lines`,
}));

const menuId = useId();
const downloadMenu = ref<InstanceType<typeof Menu> | null>(null);
const downloadItems = computed(() => [
  {
    label: props.filtering ? "Copy filtered lines" : "Copy visible lines",
    command: () => emit("copy"),
  },
  { separator: true },
  {
    label: "All buffered lines",
    command: () => emit("download", "all"),
  },
  {
    label: props.filtering ? "Filtered lines only" : "Visible lines",
    command: () => emit("download", "visible"),
  },
]);

const status = computed(() => {
  if (props.error) return props.error;
  if (!props.filtering) return `${props.totalCount.toLocaleString()} lines`;
  return `${props.matchCount.toLocaleString()} of ${props.totalCount.toLocaleString()} lines`;
});
</script>

<template>
  <div
    class="flex flex-wrap items-center gap-2 border-b border-surface-200 bg-surface-0 px-3 py-2 dark:border-surface-800 dark:bg-surface-950"
  >
    <slot name="controls" />
    <div class="flex min-w-48 flex-1 items-center gap-1">
      <IconField :class="[searchFieldClass, 'min-w-0 flex-1']">
        <InputIcon :class="[searchIconLeftClass, 'left-2.5']">
          <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="14" />
        </InputIcon>
        <InputText
          v-model="text"
          type="search"
          :placeholder="regex ? 'Filter by regex' : 'Filter logs'"
          aria-label="Filter logs"
          :invalid="Boolean(error)"
          :class="inputClass"
          data-test="log-filter"
        />
      </IconField>
      <Button
        type="button"
        size="small"
        :severity="caseSensitive ? 'primary' : 'secondary'"
        text
        :aria-pressed="caseSensitive"
        aria-label="Match case"
        title="Match case"
        @click="caseSensitive = !caseSensitive"
      >
        <template #icon>
          <AppIcon
            :icon="{ type: 'lucide', value: 'case-sensitive' }"
            :size="15"
          />
        </template>
      </Button>
      <Button
        type="button"
        size="small"
        :severity="regex ? 'primary' : 'secondary'"
        text
        :aria-pressed="regex"
        aria-label="Use regular expression"
        title="Use regular expression"
        data-test="log-regex"
        @click="regex = !regex"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'regex' }" :size="15" />
        </template>
      </Button>
    </div>
    <SelectButton
      v-model="levels"
      :options="levelOptions"
      option-label="label"
      option-value="value"
      multiple
      aria-label="Filter by level"
      :pt="{
        pcToggleButton: {
          root: {
            class: segmentTextOption('px-1.5 text-[11px] font-semibold'),
          },
        },
      }"
    >
      <template #option="{ option }">
        <span :title="option.title">{{ option.label }}</span>
      </template>
    </SelectButton>
    <span
      class="min-w-24 text-xs tabular-nums"
      :class="error ? 'text-red-600 dark:text-red-400' : 'text-muted-color'"
      role="status"
      aria-live="polite"
      data-test="log-count"
      >{{ status }}</span
    >
    <div class="ml-auto flex shrink-0 flex-wrap items-center gap-1">
      <slot name="range" />
      <Button
        type="button"
        size="small"
        severity="secondary"
        :label="following ? 'Following' : 'Paused'"
        :aria-pressed="following"
        title="Follow new lines (scrolling up pauses)"
        data-test="log-follow"
        @click="following = !following"
      >
        <template #icon>
          <AppIcon
            :icon="{ type: 'lucide', value: following ? 'pause' : 'play' }"
            :size="14"
          />
        </template>
      </Button>
      <Button
        v-if="hasTimestamps"
        type="button"
        size="small"
        :severity="timestamps ? 'primary' : 'secondary'"
        text
        :aria-pressed="timestamps"
        aria-label="Show timestamps"
        title="Show timestamps"
        data-test="log-timestamps"
        @click="timestamps = !timestamps"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'clock' }" :size="15" />
        </template>
      </Button>
      <Button
        type="button"
        size="small"
        :severity="wrap ? 'primary' : 'secondary'"
        text
        :aria-pressed="wrap"
        aria-label="Wrap lines"
        title="Wrap lines"
        data-test="log-wrap"
        @click="wrap = !wrap"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'wrap-text' }" :size="15" />
        </template>
      </Button>
      <Button
        type="button"
        size="small"
        severity="secondary"
        text
        aria-label="Clear"
        title="Clear"
        @click="emit('clear')"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'eraser' }" :size="15" />
        </template>
      </Button>
      <Button
        type="button"
        size="small"
        severity="secondary"
        text
        aria-label="Copy or download logs"
        title="Copy or download logs"
        aria-haspopup="true"
        :aria-controls="menuId"
        data-test="log-download"
        @click="downloadMenu?.toggle($event)"
      >
        <template #icon>
          <AppIcon :icon="{ type: 'lucide', value: 'download' }" :size="15" />
        </template>
      </Button>
      <Menu :id="menuId" ref="downloadMenu" :model="downloadItems" popup />
    </div>
  </div>
</template>
