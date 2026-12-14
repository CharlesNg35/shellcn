<script setup lang="ts">
import { computed, onMounted, ref, useId } from "vue";
import Button from "primevue/button";
import Checkbox from "primevue/checkbox";
import InputText from "primevue/inputtext";
import AppIcon from "@/components/AppIcon.vue";
import { btnGhost, fieldLabel } from "@/primevue/preset";
import type { PendingConfirm } from "@/stores/aiChat";
import { RiskLevel } from "@/types/projection";
import { phraseMatches as matchesPhrase } from "@/panels/shared/typedPhrase";

const props = defineProps<{ pending: PendingConfirm }>();
const emit = defineEmits<{
  approve: [remember: boolean, phrase: string];
  reject: [];
}>();

const root = ref<HTMLElement | null>(null);
const titleId = useId();
const routeId = useId();
const remember = ref(false);
const showDetails = ref(false);
const canRemember = computed(
  () =>
    !props.pending.destructive &&
    !props.pending.critical &&
    props.pending.risk === RiskLevel.Write,
);
const typed = ref("");
const typedId = useId();
// The server runs a critical call only when what is typed here matches the
// call's own phrase, so the typed text is sent with the approval.
const phrase = computed(() =>
  props.pending.critical ? (props.pending.target ?? "") : "",
);
const phraseMatches = computed(
  () =>
    !props.pending.critical ||
    (Boolean(phrase.value) && matchesPhrase(typed.value, phrase.value)),
);

const rows = computed(() => {
  const out: { key: string; value: string }[] = [];
  for (const [k, v] of Object.entries(props.pending.params ?? {})) {
    out.push({ key: k, value: formatValue(v) });
  }
  for (const [k, v] of Object.entries(props.pending.body ?? {})) {
    out.push({ key: k, value: formatValue(v) });
  }
  return out;
});

const approveLabel = computed(() =>
  props.pending.destructive ? "Run anyway" : "Approve",
);

function formatValue(value: unknown): string {
  if (typeof value === "string") return value;
  if (value === null || value === undefined) return "";
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

// The prompt takes focus so it is announced and Tab reaches its buttons, but
// not from someone mid-sentence in a text field: their keys would be lost.
function typingElsewhere(): boolean {
  const active = document.activeElement;
  const editable =
    active instanceof HTMLTextAreaElement ||
    (active instanceof HTMLInputElement && active.type === "text");
  return editable && active.value !== "" && !root.value?.contains(active);
}

onMounted(() => {
  if (!typingElsewhere()) root.value?.focus({ preventScroll: true });
});

function reject(): void {
  emit("reject");
}

function approve(): void {
  if (!phraseMatches.value) return;
  emit("approve", canRemember.value && remember.value, typed.value);
}
</script>

<template>
  <div
    ref="root"
    class="shrink-0 rounded-lg px-3 pt-2 outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
    role="alertdialog"
    aria-label="Confirm assistant action"
    :aria-describedby="`${titleId} ${routeId}`"
    tabindex="-1"
    data-ai-confirm
    @keydown.esc.stop.prevent="reject"
  >
    <div
      class="overflow-hidden rounded-lg border"
      :class="
        pending.destructive
          ? 'border-rose-300 bg-rose-50/60 dark:border-rose-900/70 dark:bg-rose-950/30'
          : 'border-surface-200 bg-surface-50 dark:border-surface-700 dark:bg-surface-900/60'
      "
    >
      <div class="flex min-w-0 items-center gap-2 px-3 py-2">
        <AppIcon
          :icon="{
            type: 'lucide',
            value: pending.destructive ? 'triangle-alert' : 'shield-question',
          }"
          :size="15"
          class="shrink-0"
          :class="
            pending.destructive
              ? 'text-rose-600 dark:text-rose-400'
              : 'text-amber-600 dark:text-amber-400'
          "
        />
        <span
          :id="titleId"
          class="shrink-0 text-sm font-medium text-surface-800 dark:text-surface-100"
        >
          {{
            pending.destructive ? "Allow destructive action?" : "Allow action?"
          }}
        </span>
        <code
          :id="routeId"
          class="min-w-0 truncate rounded bg-surface-0 px-1.5 py-0.5 text-xs text-surface-600 dark:bg-surface-800 dark:text-surface-300"
          :title="pending.routeId"
        >
          {{ pending.routeId }}
        </code>
        <Button
          v-if="rows.length"
          type="button"
          text
          severity="secondary"
          size="small"
          class="ml-auto shrink-0 gap-1 px-1.5 py-0.5 text-xs text-muted-color"
          :aria-expanded="showDetails"
          @click="showDetails = !showDetails"
        >
          {{ showDetails ? "Hide" : "Details" }}
          <AppIcon
            :icon="{
              type: 'lucide',
              value: showDetails ? 'chevron-up' : 'chevron-down',
            }"
            :size="13"
          />
        </Button>
      </div>

      <dl
        v-if="rows.length && showDetails"
        class="grid max-h-40 grid-cols-[minmax(5rem,auto)_1fr] gap-x-3 gap-y-1.5 overflow-auto border-t px-3 py-2 text-xs"
        :class="
          pending.destructive
            ? 'border-rose-200/70 dark:border-rose-900/50'
            : 'border-surface-200 dark:border-surface-700'
        "
      >
        <template v-for="row in rows" :key="row.key">
          <dt class="font-medium text-muted-color">
            {{ row.key }}
          </dt>
          <dd
            class="min-w-0 wrap-break-word text-surface-700 dark:text-surface-200"
            :title="row.value"
          >
            {{ row.value }}
          </dd>
        </template>
      </dl>

      <div
        v-if="phrase"
        class="flex flex-col gap-1.5 border-t border-rose-200/70 px-3 py-2 dark:border-rose-900/50"
      >
        <label :for="typedId" :class="fieldLabel">
          Type <strong class="font-mono select-all">{{ phrase }}</strong> to
          allow this
        </label>
        <InputText
          :id="typedId"
          v-model="typed"
          size="small"
          autocomplete="off"
          spellcheck="false"
          @keydown.enter.prevent="approve"
        />
      </div>

      <div
        class="flex flex-wrap items-center gap-x-3 gap-y-2 border-t px-3 py-2"
        :class="
          pending.destructive
            ? 'border-rose-200/70 dark:border-rose-900/50'
            : 'border-surface-200 dark:border-surface-700'
        "
      >
        <label
          v-if="canRemember"
          class="flex cursor-pointer items-center gap-2 text-xs text-surface-600 dark:text-surface-300"
        >
          <Checkbox v-model="remember" binary input-id="ai-remember-confirm" />
          Always allow in this conversation
        </label>
        <div class="ml-auto flex items-center gap-2">
          <Button :pt="{ root: btnGhost }" size="small" @click="reject">
            Reject
          </Button>
          <Button
            size="small"
            :severity="pending.destructive ? 'danger' : 'primary'"
            :disabled="!phraseMatches"
            @click="approve"
          >
            {{ approveLabel }}
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
