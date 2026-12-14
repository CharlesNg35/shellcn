<script setup lang="ts">
import { computed, nextTick, ref, toRef, useId, watch } from "vue";
import Dialog from "primevue/dialog";
import Button from "primevue/button";
import InputText from "primevue/inputtext";
import Message from "primevue/message";
import type { ApiFieldError } from "@/api/client";
import type { Action, ResourceIdentity, Row } from "@/types/projection";
import { dialogRoot, fieldHelp, fieldLabel } from "@/primevue/preset";
import SchemaForm from "../form/SchemaForm.vue";
import { needsWideDialog } from "../form/layout";
import { useDirtyGuard } from "./useDirtyGuard";
import { phraseMatches as matchesPhrase } from "./typedPhrase";
import ActionPreviewList from "./ActionPreviewList.vue";
import { PREVIEW_IDS_KEY, useActionPreview } from "./useActionPreview";
import { actionVerb } from "./actionTarget";
import { countNoun } from "@/lib/plural";

export interface ConfirmView {
  header: string;
  // button is the confirm button's label, e.g. "Terminate 3 sessions".
  button: string;
  // countHelp explains a typed count, e.g. "Enter the number of selected
  // sessions."; empty when the phrase is a name.
  countHelp: string;
  message: string;
  // consequence is what the action replaces or destroys for the input typed
  // so far; it leads the warning when a phrase is asked for.
  consequence?: string;
  phrase: string;
  // held is set when the phrase is the gateway's, from a held request; it is
  // then typed as given, never replaced by a preview's count.
  held?: boolean;
  // context names the whole held target (each route parameter), shown above
  // the phrase so a person sees exactly what is affected.
  context?: { name: string; value: string }[];
  targets: string[];
  dangerous: boolean;
  // critical is the action's criticality for the input typed so far.
  critical: boolean;
  // reversible: a critical action that can be undone; it still asks for the
  // phrase but does not say it cannot be undone.
  reversible?: boolean;
  tone: "danger" | "warn" | undefined;
}

const LISTED_TARGETS = 5;

const props = defineProps<{
  action: Action | null;
  busy: boolean;
  error: string | null;
  connectionId: string;
  resource: ResourceIdentity | null;
  record: Row | null;
  view: ConfirmView | null;
}>();
const emit = defineEmits<{
  submit: [body?: Record<string, unknown>];
  cancel: [];
  input: [values: Record<string, unknown>, labels: Record<string, string>];
}>();

const formRef = ref<{
  submit: () => void;
  showErrors: (fields: ApiFieldError[]) => void;
  isDirty: () => boolean;
} | null>(null);
const contentEl = ref<HTMLElement | null>(null);
const typed = ref("");
let formValues: Record<string, unknown> = {};
let optionLabels: Record<string, string> = {};
function onValues(values: Record<string, unknown>): void {
  formValues = values;
  emit("input", formValues, optionLabels);
}
function onLabels(labels: Record<string, string>): void {
  optionLabels = labels;
  emit("input", formValues, optionLabels);
}
const typedId = useId();

const width = computed(() =>
  needsWideDialog(props.action?.input) ? "max-w-4xl" : "max-w-2xl",
);
const preview = useActionPreview(
  toRef(props, "connectionId"),
  toRef(props, "action"),
  computed(() => ({ resource: props.resource, record: props.record })),
);
// With a preview, what is counted and typed is the listed set, not a selection.
const previewReady = computed(
  () =>
    preview.active.value &&
    !preview.loading.value &&
    !preview.error.value &&
    preview.count.value > 0,
);
const asksPhrase = computed(() => Boolean(phrase.value) && !blocked.value);
const message = computed(() => {
  if (preview.active.value) return props.action?.confirmText ?? "";
  const base = props.view?.message ?? "";
  const consequence = props.view?.consequence ?? "";
  return asksPhrase.value
    ? base
    : [base, consequence].filter(Boolean).join(" ");
});

const dangerous = computed(() => Boolean(props.view?.dangerous));
const phrase = computed(() =>
  preview.active.value && props.view?.phrase && !props.view.held
    ? String(preview.count.value)
    : (props.view?.phrase ?? ""),
);
const phraseHelp = computed(() => {
  const noun = props.action?.noun;
  if (preview.active.value && noun && !props.view?.held)
    return `Enter the number of ${noun.other} listed.`;
  return props.view?.countHelp || "Type it exactly as shown.";
});
const phraseMatches = computed(() => matchesPhrase(typed.value, phrase.value));
const listedTargets = computed(() =>
  (props.view?.targets ?? []).slice(0, LISTED_TARGETS),
);
const moreTargets = computed(() =>
  Math.max(0, (props.view?.targets.length ?? 0) - LISTED_TARGETS),
);
const IRREVERSIBLE = "This cannot be undone.";
// The box says a critical action is irreversible once: not again when the
// message or the consequence already ends with it, and never for one that
// can be undone.
const warning = computed(() => {
  const consequence = props.view?.consequence ?? "";
  const said = [message.value, consequence].some((text) =>
    text.trimEnd().endsWith(IRREVERSIBLE),
  );
  const closing = props.view?.critical
    ? said || props.view?.reversible
      ? ""
      : IRREVERSIBLE
    : "This runs with elevated privileges on the target.";
  return [consequence, closing].filter(Boolean).join(" ");
});
const confirmLabel = computed(() => {
  const action = props.action;
  if (action?.preview && action.noun && previewReady.value)
    return `${actionVerb(action)} ${countNoun(preview.count.value, action.noun)}`;
  return props.view?.button || action?.label || "Confirm";
});
const blocked = computed(() => preview.active.value && !previewReady.value);

watch(
  () => props.action,
  () => {
    typed.value = "";
    formValues = {};
    optionLabels = {};
  },
);

// The typed confirmation phrase is not user data: backing out of a dangerous
// action must never ask for a second confirmation.
const { confirmBeforeDiscard } = useDirtyGuard({
  isDirty: () =>
    !props.busy && !props.view?.held && Boolean(formRef.value?.isDirty()),
  header: "Discard this action?",
  message: "The values you entered will be lost.",
});

function requestCancel(): void {
  if (props.busy) return;
  void confirmBeforeDiscard(() => emit("cancel"));
}

function onVisible(open: boolean): void {
  if (!open) requestCancel();
}

function confirm(): void {
  if (props.busy || blocked.value || !phraseMatches.value) return;
  if (props.action?.input) formRef.value?.submit();
  else if (preview.active.value)
    emit("submit", { [PREVIEW_IDS_KEY]: preview.ids.value });
  else emit("submit");
}

function onFormSubmit(body: Record<string, unknown>): void {
  if (!phraseMatches.value) return;
  emit("submit", body);
}

// The typed name takes focus over the input form, so the user reads what
// they are about to destroy first; a bare destructive confirm focuses Cancel
// (via autofocus) so Enter never runs it by accident.
async function onShow(): Promise<void> {
  await nextTick();
  if (!props.action?.input && !phrase.value) return;
  const target = phrase.value
    ? document.getElementById(typedId)
    : contentEl.value?.querySelector<HTMLElement>(
        "input:not([type=hidden]), textarea, [role=combobox]",
      );
  // The Dialog refocuses its [autofocus] element after the enter transition.
  contentEl.value
    ?.querySelectorAll("[autofocus]")
    .forEach((el) => el.removeAttribute("autofocus"));
  target?.setAttribute("autofocus", "");
  target?.focus();
}

// When the gateway holds the call, the dialog stays open and now asks for the
// gateway's phrase: that is where the person's attention goes.
watch(
  () => props.view?.held,
  async (held) => {
    if (!held) return;
    typed.value = "";
    await nextTick();
    const target = document.getElementById(typedId);
    contentEl.value
      ?.querySelectorAll("[autofocus]")
      .forEach((el) => el.removeAttribute("autofocus"));
    target?.setAttribute("autofocus", "");
    target?.focus();
  },
);

defineExpose({
  showErrors: (fields: ApiFieldError[]) => formRef.value?.showErrors(fields),
});
</script>

<template>
  <Dialog
    :visible="!!action"
    modal
    :header="view?.header ?? action?.label"
    :closable="!busy"
    :close-on-escape="!busy"
    :dismissable-mask="false"
    :pt="{ root: dialogRoot(width) }"
    @update:visible="onVisible"
    @show="onShow"
  >
    <div v-if="action" ref="contentEl" class="flex min-w-0 flex-col gap-4">
      <p v-if="message" class="text-sm text-surface-600 dark:text-surface-300">
        {{ message }}
      </p>
      <ActionPreviewList
        v-if="preview.active.value"
        :items="preview.items.value"
        :loading="preview.loading.value"
        :error="preview.error.value"
        :summary="preview.summary.value"
        :capped="preview.capped.value"
        :empty-text="preview.emptyText.value"
      />
      <ul
        v-if="listedTargets.length"
        class="flex flex-col gap-1 rounded-md border border-surface-200 px-3 py-2 font-mono text-xs text-surface-700 dark:border-surface-700 dark:text-surface-200"
        aria-label="Selected items"
      >
        <li v-for="(name, i) in listedTargets" :key="i" class="truncate">
          {{ name }}
        </li>
        <li v-if="moreTargets" class="text-muted-color">
          and {{ moreTargets }} more
        </li>
      </ul>
      <Message v-if="error" severity="error">{{ error }}</Message>

      <SchemaForm
        v-if="action.input"
        ref="formRef"
        :schema="action.input"
        :busy="busy"
        :connection-id="connectionId"
        :resource="resource"
        :record="record"
        @submit="onFormSubmit"
        @update:model-value="onValues"
        @update:option-labels="onLabels"
      />

      <div v-if="phrase && !blocked" class="flex min-w-0 flex-col gap-1.5">
        <Message v-if="warning" severity="error">{{ warning }}</Message>
        <p
          v-if="view?.context?.length"
          :id="`${typedId}-context`"
          class="min-w-0 text-sm wrap-break-word text-surface-700 dark:text-surface-200"
        >
          <span class="text-muted-color">Affects</span>
          <span v-for="(c, i) in view.context" :key="c.name">
            {{ i ? " · " : " "
            }}<span class="text-muted-color">{{ c.name }}</span> {{ " "
            }}<strong class="font-mono"
              ><bdi>{{ c.value }}</bdi></strong
            >
          </span>
        </p>
        <label :for="typedId" :class="fieldLabel">
          Type
          <strong class="font-mono select-all"
            ><bdi>{{ phrase }}</bdi></strong
          >
          to confirm
        </label>
        <InputText
          :id="typedId"
          v-model="typed"
          autocomplete="off"
          spellcheck="false"
          :aria-describedby="
            view?.context?.length
              ? `${typedId}-context ${typedId}-help`
              : `${typedId}-help`
          "
          @keydown.enter.prevent="confirm"
        />
        <p :id="`${typedId}-help`" :class="fieldHelp">
          {{ phraseHelp }}
        </p>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          severity="secondary"
          variant="text"
          label="Cancel"
          :disabled="busy"
          :autofocus="dangerous && !action?.input && !phrase"
          @click="requestCancel"
        />
        <Button
          type="button"
          :label="confirmLabel"
          :severity="view?.tone"
          :loading="busy"
          :disabled="busy || blocked || !phraseMatches"
          :autofocus="!dangerous && !action?.input"
          @click="confirm"
        />
      </div>
    </template>
  </Dialog>
</template>
