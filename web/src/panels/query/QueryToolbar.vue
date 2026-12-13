<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import Select from "primevue/select";
import Tag from "primevue/tag";
import AppIcon from "@/components/AppIcon.vue";
import type { Option, StreamControl } from "@/types/projection";
import { ariaShortcut, shortcutLabel } from "./queryShortcuts";

const props = defineProps<{
  controls: StreamControl[];
  values: Record<string, string>;
  options: Record<string, Option[]>;
  loading: Record<string, boolean>;
  contextLocked: boolean;
  executeLabel: string;
  cancelLabel: string;
  running: boolean;
  cancelling: boolean;
  canCancel: boolean;
  canRun: boolean;
  runAtCursor: boolean;
  hasSelection: boolean;
  canExplain: boolean;
  canFormat: boolean;
  inTransaction: boolean;
  readOnly: boolean;
  transactions: boolean;
}>();

const manualCommit = defineModel<boolean>("manualCommit", { default: false });

const commitModes = [
  { label: "Auto-commit", value: false },
  { label: "Manual commit", value: true },
];

const emit = defineEmits<{
  select: [param: string, value: string];
  run: [];
  runAll: [];
  explain: [analyze: boolean];
  format: [];
  cancel: [];
  history: [];
  save: [];
  commit: [];
  rollback: [];
}>();

// The button runs the selection, or every statement; the statement at the
// cursor is a keystroke away and in the menu.
const buttonKey = computed(() =>
  props.hasSelection || !props.runAtCursor ? "run" : "runAll",
);
const runScope = computed(() => {
  if (props.hasSelection) return "Run the selection";
  return props.runAtCursor ? "Run the statement at the cursor" : "Run";
});
const runTitle = computed(() => {
  const button = props.hasSelection
    ? "Run the selection"
    : props.runAtCursor
      ? "Run all statements"
      : "Run";
  const hint =
    props.runAtCursor && !props.hasSelection
      ? ` · ${shortcutLabel("run")} runs the statement at the cursor`
      : "";
  return `${button} (${shortcutLabel(buttonKey.value)})${hint}`;
});

const moreMenu = ref<{ toggle: (event: Event) => void } | null>(null);
const moreItems = computed(() => [
  {
    label: `${runScope.value}`,
    shortcut: shortcutLabel("run"),
    disabled: !props.canRun,
    command: () => emit("run"),
  },
  {
    label: "Run all statements",
    shortcut: shortcutLabel("runAll"),
    disabled: !props.canRun,
    command: () => emit("runAll"),
  },
  ...(props.canExplain
    ? [
        { separator: true },
        {
          label: "Explain plan",
          shortcut: shortcutLabel("explain"),
          disabled: !props.canRun,
          command: () => emit("explain", false),
        },
        {
          label: "Explain analyze (runs the statement)",
          disabled: !props.canRun,
          command: () => emit("explain", true),
        },
      ]
    : []),
]);

function optionsFor(ctrl: StreamControl): Option[] {
  return props.options[ctrl.param] ?? [];
}

const shownControls = computed(() =>
  props.controls.filter(
    (ctrl) => optionsFor(ctrl).length || props.loading[ctrl.param],
  ),
);
</script>

<template>
  <div
    class="flex flex-wrap items-center gap-2 border-b border-surface-200 px-3 py-1.5 dark:border-surface-800"
    data-test="query-toolbar"
  >
    <div class="flex min-w-0 flex-1 flex-wrap items-center gap-2">
      <span
        v-for="ctrl in shownControls"
        :key="ctrl.param"
        class="flex min-w-0 items-center gap-1.5"
      >
        <span class="shrink-0 text-xs text-muted-color" aria-hidden="true">{{
          ctrl.label
        }}</span>
        <Select
          :model-value="values[ctrl.param]"
          :options="optionsFor(ctrl)"
          option-label="label"
          option-value="value"
          :placeholder="ctrl.label"
          :aria-label="ctrl.label"
          :loading="loading[ctrl.param]"
          :disabled="contextLocked"
          :title="
            contextLocked
              ? 'Commit or roll back the open transaction to switch'
              : ctrl.label
          "
          filter
          :filter-placeholder="`Find ${ctrl.label?.toLowerCase() ?? ''}`"
          size="small"
          class="!w-44 max-w-full min-w-0"
          :data-test="`query-control-${ctrl.param}`"
          @update:model-value="emit('select', ctrl.param, String($event))"
        />
      </span>
      <Tag
        v-if="readOnly"
        severity="info"
        title="This connection is read-only: statements that change data or schema are refused."
        data-test="query-read-only"
        class="shrink-0"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'lock' }" :size="12" />
        Read-only
      </Tag>
      <Select
        v-else-if="transactions"
        v-model="manualCommit"
        :options="commitModes"
        option-label="label"
        option-value="value"
        aria-label="Transaction mode"
        title="Auto-commit makes every statement permanent at once; manual commit keeps changes in a transaction until you commit or roll back."
        :disabled="inTransaction || running"
        size="small"
        class="!w-36 shrink-0"
        data-test="query-commit-mode"
      />
      <span
        v-if="inTransaction"
        class="flex shrink-0 items-center gap-1"
        data-test="query-transaction-controls"
      >
        <Tag
          severity="warn"
          value="Open transaction"
          title="Changes are not committed yet. Commit or roll back before closing this tab."
          data-test="query-open-transaction"
        />
        <Button
          type="button"
          size="small"
          severity="success"
          :disabled="running"
          data-test="query-commit"
          @click="emit('commit')"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'check' }" :size="14" />
          Commit
        </Button>
        <Button
          type="button"
          size="small"
          severity="danger"
          outlined
          :disabled="running"
          data-test="query-rollback"
          @click="emit('rollback')"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'undo-2' }" :size="14" />
          Roll back
        </Button>
      </span>
    </div>
    <div class="flex shrink-0 items-center gap-1">
      <Button
        type="button"
        text
        rounded
        size="small"
        severity="secondary"
        :aria-label="`History and saved queries (${shortcutLabel('history')})`"
        :title="`History and saved queries (${shortcutLabel('history')})`"
        :aria-keyshortcuts="ariaShortcut('history')"
        data-test="query-history-button"
        @click="emit('history')"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'history' }" :size="16" />
      </Button>
      <Button
        type="button"
        text
        rounded
        size="small"
        severity="secondary"
        aria-label="Save query"
        title="Save query"
        data-test="query-save-button"
        @click="emit('save')"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'bookmark-plus' }"
          :size="16"
        />
      </Button>
      <Button
        v-if="canFormat"
        type="button"
        text
        rounded
        size="small"
        severity="secondary"
        :aria-label="`Format query (${shortcutLabel('format')})`"
        :title="`Format query (${shortcutLabel('format')})`"
        :aria-keyshortcuts="ariaShortcut('format')"
        data-test="query-format-button"
        @click="emit('format')"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'wand-sparkles' }"
          :size="16"
        />
      </Button>
      <Button
        v-if="canExplain"
        type="button"
        text
        size="small"
        severity="secondary"
        :disabled="!canRun"
        :title="`Show the plan of the statement at the cursor (${shortcutLabel('explain')})`"
        :aria-keyshortcuts="ariaShortcut('explain')"
        data-test="query-explain-button"
        @click="emit('explain', false)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'git-fork' }" :size="14" />
        <span class="hidden xl:inline">Explain</span>
      </Button>
      <Button
        v-if="running && canCancel"
        type="button"
        size="small"
        severity="secondary"
        outlined
        :loading="cancelling"
        @click="emit('cancel')"
      >
        {{ cancelLabel }}
      </Button>
      <div class="flex items-center">
        <Button
          type="button"
          size="small"
          class="!rounded-r-none"
          :loading="running"
          :disabled="!canRun"
          :title="runTitle"
          :aria-keyshortcuts="ariaShortcut(buttonKey)"
          data-test="query-run-button"
          @click="emit('runAll')"
        >
          <AppIcon
            v-if="!running"
            :icon="{ type: 'lucide', value: 'play' }"
            :size="14"
          />
          {{ executeLabel }}
          <kbd
            class="ml-1 hidden rounded border border-white/50 px-1 font-sans text-[10px] font-medium sm:inline"
            aria-hidden="true"
            >{{ shortcutLabel(buttonKey) }}</kbd
          >
        </Button>
        <Button
          type="button"
          size="small"
          class="!rounded-l-none border-l border-white/25 !px-1.5"
          aria-label="More run options"
          aria-haspopup="true"
          data-test="query-run-menu"
          @click="moreMenu?.toggle($event)"
        >
          <AppIcon
            :icon="{ type: 'lucide', value: 'chevron-down' }"
            :size="14"
          />
        </Button>
        <Menu ref="moreMenu" :model="moreItems" popup>
          <template #item="{ item, props: itemProps }">
            <a
              v-bind="itemProps.action"
              class="flex w-full items-center justify-between gap-6"
            >
              <span>{{ item.label }}</span>
              <kbd
                v-if="item.shortcut"
                class="text-[10px] text-muted-color"
                aria-hidden="true"
                >{{ item.shortcut }}</kbd
              >
            </a>
          </template>
        </Menu>
      </div>
    </div>
  </div>
</template>
