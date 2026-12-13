<script setup lang="ts">
import { computed } from "vue";
import { RiskLevel, type Action } from "@/types/projection";
import { useConnectionsStore } from "@/stores/connections";
import ActionConfirmDialog, {
  type ConfirmView,
} from "./ActionConfirmDialog.vue";
import { pendingConfirmation } from "./heldConfirmation";

// A route the manifest did not mark critical (a form, an editor save) can still
// be held by the gateway; this asks for the phrase so the caller's request is
// resent with it. A count is typed for a list of targets, else the connection
// name, which is always known here.
const connections = useConnectionsStore();
const held = computed(() => pendingConfirmation.value?.held ?? null);

const action = computed<Action | null>(() =>
  held.value
    ? {
        id: "held-confirmation",
        label: "Confirm",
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
  const name = connections.byId(h.connectionId)?.name ?? h.connectionId;
  return {
    header: "Confirm critical operation",
    button: "Confirm",
    countHelp: h.count ? "Enter the number of targets." : "",
    message: h.count
      ? `This operation acts on ${h.count} targets and cannot be undone.`
      : `This operation on ${name} is critical and cannot be undone.`,
    phrase: h.count ? String(h.count) : name,
    targets: [],
    dangerous: true,
    critical: true,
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
