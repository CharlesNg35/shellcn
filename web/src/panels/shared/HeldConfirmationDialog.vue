<script setup lang="ts">
import { computed } from "vue";
import { RiskLevel, type Action } from "@/types/projection";
import { useConnectionsStore } from "@/stores/connections";
import ActionConfirmDialog, {
  type ConfirmView,
} from "./ActionConfirmDialog.vue";
import { pendingConfirmation } from "./heldConfirmation";

// A route the manifest did not mark critical (a form, an editor save) can still
// be held by the gateway. This shows what the gateway says will run and asks
// for the phrase the gateway derived from the request, never one of its own.
const connections = useConnectionsStore();
const held = computed(() => pendingConfirmation.value?.held ?? null);

const action = computed<Action | null>(() =>
  held.value
    ? {
        id: "held-confirmation",
        label: held.value.prompt.action,
        routeId: held.value.routeId,
        risk: RiskLevel.Destructive,
        critical: true,
        requiresConfirm: true,
      }
    : null,
);

const view = computed<ConfirmView | null>(() => {
  const h = held.value;
  if (!h) return null;
  const { action: label, expected, targets = [], count } = h.prompt;
  const where = connections.byId(h.connectionId)?.name ?? h.connectionId;
  return {
    header: `${label} on ${where}`,
    button: label,
    countHelp: count ? `Enter the number of targets: ${count}.` : "",
    message: count
      ? `${label} acts on ${count} targets.`
      : `${label} acts on ${targets[0] ?? expected}.`,
    phrase: expected,
    held: true,
    context: count ? [] : (h.prompt.context ?? []),
    targets: count ? targets : [],
    dangerous: true,
    critical: true,
    reversible: Boolean(h.prompt.reversible),
    tone: "danger",
  };
});

function answer(confirmed: boolean): void {
  pendingConfirmation.value?.answer(
    confirmed ? (view.value?.phrase ?? null) : null,
  );
}
</script>

<template>
  <ActionConfirmDialog
    :action="action"
    :busy="false"
    :error="null"
    :connection-id="held?.connectionId ?? ''"
    :resource="null"
    :record="null"
    :view="view"
    @submit="answer(true)"
    @cancel="answer(false)"
  />
</template>
