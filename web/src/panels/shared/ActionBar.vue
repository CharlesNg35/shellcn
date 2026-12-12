<script setup lang="ts">
import { computed, ref } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import { useToast } from "primevue/usetoast";
import { ApiError } from "@/api/client";
import { fetchDoc, resolveBody, runFormAction } from "@/api/dataSource";
import { resolveBrowserURL } from "@/api/proxy";
import {
  RiskLevel,
  type Action,
  type ResourceIdentity,
  type Row,
} from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import { useDialogOpener } from "../core/closeGuard";
import { useDockStore, type DockItem } from "@/stores/dock";
import ActionConfirmDialog from "./ActionConfirmDialog.vue";
import {
  actionTone,
  confirmTone,
  isActionEnabled,
  isActionShown,
  isDangerous,
  needsConfirmation,
  primaryActionId,
  riskMenuClass,
} from "./actionRules";
import {
  confirmHeader,
  confirmMessage,
  confirmPhrase,
  recordIdentity,
  targetLabel,
  type ActionTarget,
} from "./actionTarget";
import { runBulk } from "./runBulk";

const dock = useDockStore();
const openDialog = useDialogOpener();

const props = withDefaults(
  defineProps<{
    connectionId: string;
    actions: Action[];
    resource?: ResourceIdentity | null;
    record?: Row | null;
    resources?: ResourceIdentity[] | null;
    records?: Row[] | null;
    scope?: Record<string, string> | null;
    maxInline?: number;
    // primary promotes the bar's first write action to the one solid button
    // (a list toolbar's "New"); detail headers and selection bars stay quiet.
    primary?: boolean;
    // folded shows labelled actions as icons (label kept as tooltip and
    // accessible name) when the host is short of room.
    folded?: boolean;
  }>(),
  {
    primary: false,
    folded: false,
    resource: null,
    record: null,
    resources: null,
    records: null,
    scope: null,
    maxInline: 5,
  },
);

function actionTargets(): ActionTarget[] {
  if (props.records?.length) {
    return props.records.map((record, index) => ({
      resource: props.resources?.[index] ?? record.ref ?? null,
      record,
    }));
  }
  if (props.resources?.length) {
    return props.resources.map((resource) => ({ resource, record: null }));
  }
  if (props.resource || props.record) {
    return [
      {
        resource: props.resource ?? props.record?.ref ?? null,
        record: props.record ?? null,
      },
    ];
  }
  return [];
}

function firstTarget(): ActionTarget {
  return (
    actionTargets()[0] ?? {
      resource: props.resource ?? null,
      record: props.record ?? null,
    }
  );
}

function targetContext(target: ActionTarget) {
  return { resource: target.resource, record: target.record };
}

const ruleRecords = computed<Row[]>(() =>
  props.records?.length ? props.records : props.record ? [props.record] : [],
);
function isEnabled(action: Action): boolean {
  return isActionEnabled(action, ruleRecords.value);
}

const emit = defineEmits<{
  done: [action: Action, result?: Record<string, unknown>];
}>();

const toast = useToast();
const pending = ref<Action | null>(null);
const busy = ref(false);
const busyAction = ref<string | null>(null);
const error = ref<string | null>(null);
const confirmDialog = ref<{
  showErrors: (fields: ApiError["fields"]) => void;
} | null>(null);

type RenderUnit =
  | { kind: "button"; action: Action }
  | { kind: "menu"; key: string; label: string; actions: Action[] };

const shownActions = computed(() => {
  const count = actionTargets().length;
  return props.actions.filter((action) =>
    isActionShown(action, count, ruleRecords.value),
  );
});

const primaryId = computed(() =>
  props.primary ? primaryActionId(shownActions.value) : null,
);

function iconOnly(action: Action): boolean {
  return Boolean(action.iconOnly || (props.folded && action.icon));
}

function toneFor(action: Action) {
  return actionTone(action, action.id === primaryId.value);
}

function groupTone(actions: Action[]) {
  return actions.every((a) => a.risk === RiskLevel.Destructive)
    ? "danger"
    : "secondary";
}

// Destructive buttons trail the bar, so they are the first to fold into the
// overflow menu and never sit between everyday actions.
function isDestructiveButton(unit: RenderUnit): boolean {
  return unit.kind === "button" && unit.action.risk === RiskLevel.Destructive;
}

const renderUnits = computed<RenderUnit[]>(() => {
  const groups = new Map<string, Extract<RenderUnit, { kind: "menu" }>>();
  const units: RenderUnit[] = [];
  for (const action of shownActions.value) {
    if (action.group) {
      let unit = groups.get(action.group);
      if (!unit) {
        unit = {
          kind: "menu",
          key: `g:${action.group}`,
          label: action.group,
          actions: [],
        };
        groups.set(action.group, unit);
        units.push(unit);
      }
      unit.actions.push(action);
    } else {
      units.push({ kind: "button", action });
    }
  }
  return [
    ...units.filter((u) => !isDestructiveButton(u)),
    ...units.filter(isDestructiveButton),
  ];
});

const layout = computed<{ visible: RenderUnit[]; overflow: Action[] }>(() => {
  const units = renderUnits.value;
  const maxInline = Math.max(1, props.maxInline);
  if (units.length <= maxInline) return { visible: units, overflow: [] };
  const visible = [...units];
  const overflow: Action[] = [];
  for (
    let i = visible.length - 1;
    i >= 0 && visible.length > maxInline - 1;
    i--
  ) {
    const u = visible[i];
    if (u.kind === "button") {
      overflow.unshift(u.action);
      visible.splice(i, 1);
    }
  }
  return { visible, overflow };
});

function menuModel(actions: Action[]) {
  return actions.map((action) => ({
    label: action.label,
    action,
    disabled: !isEnabled(action) || busyAction.value === action.id,
    command: () => {
      if (isEnabled(action)) trigger(action);
    },
  }));
}

const menus = ref(new Map<string, { toggle: (event: Event) => void }>());
function setMenu(key: string, el: unknown): void {
  if (el) menus.value.set(key, el as { toggle: (event: Event) => void });
  else menus.value.delete(key);
}
function toggleMenu(key: string, event: Event): void {
  menus.value.get(key)?.toggle(event);
}

function dockKey(action: Action): string {
  const target = firstTarget();
  if (target.resource?.uid) return target.resource.uid;
  const identity = target.record ? recordIdentity(target.record) : null;
  if (identity) return identity;
  const params = actionParams(action, target);
  const sig = Object.keys(params)
    .sort()
    .map((k) => `${k}=${params[k]}`)
    .join("&");
  return sig || "connection";
}

function dockItem(action: Action): DockItem {
  const target = firstTarget();
  const ref = target.resource;
  return {
    id: `${action.id}:${dockKey(action)}`,
    title: ref?.name ? `${ref.name} · ${action.label}` : action.label,
    icon: action.icon,
    panel: action.panel as string,
    source: {
      routeId: action.routeId,
      method: action.method,
      params: actionParams(action, target),
    },
    config: action.config,
    resource: ref,
    record: target.record,
    requiresConfirm: action.requiresConfirm || action.critical || undefined,
    critical: action.critical || undefined,
  };
}

function opensPanel(action: Action): boolean {
  return Boolean(
    action.panel && (action.open === "dock" || action.open === "dialog"),
  );
}

function openPanel(action: Action): void {
  if (action.open === "dialog") {
    void openDialog(props.connectionId, dockItem(action));
  } else {
    dock.open(props.connectionId, dockItem(action));
  }
}

function trigger(action: Action): void {
  error.value = null;
  if (opensPanel(action)) {
    if (action.requiresConfirm || action.critical) pending.value = action;
    else openPanel(action);
    return;
  }
  if (action.input || needsConfirmation(action)) {
    pending.value = action;
    return;
  }
  if (action.open === "url") {
    void openURL(action);
    return;
  }
  void execute(action);
}

function actionParams(
  action: Action,
  target: ActionTarget = firstTarget(),
): Record<string, string> {
  const base = props.scope ? { ...props.scope } : {};
  if (action.params) return { ...base, ...action.params };
  const ref = target.resource;
  if (!ref) return base;
  const params: Record<string, string> = {
    ...base,
    kind: ref.kind,
    name: ref.name,
    uid: ref.uid,
  };
  if (ref.namespace) params.namespace = ref.namespace;
  if (ref.scope) params.scope = ref.scope;
  return params;
}

function actionBody(
  action: Action,
  target: ActionTarget,
  formBody?: Record<string, unknown>,
): Record<string, unknown> {
  const templated = action.body
    ? resolveBody(action.body, targetContext(target))
    : {};
  return { ...templated, ...(formBody ?? {}) };
}

function formParams(body?: Record<string, unknown>): Record<string, string> {
  const params: Record<string, string> = {};
  for (const [key, value] of Object.entries(body ?? {})) {
    if (value === undefined || value === null || value === "") continue;
    if (
      typeof value === "string" ||
      typeof value === "number" ||
      typeof value === "boolean"
    ) {
      params[key] = String(value);
    }
  }
  return params;
}

function fail(action: Action, e: unknown): void {
  const message = (e as Error).message;
  error.value = message;
  if (e instanceof ApiError && e.fields.length) {
    confirmDialog.value?.showErrors(e.fields);
  }
  toast.add({
    severity: "error",
    summary: `${action.label} failed`,
    detail: message,
    life: 6000,
  });
}

async function openURL(
  action: Action,
  body?: Record<string, unknown>,
): Promise<void> {
  error.value = null;
  busy.value = true;
  busyAction.value = action.id;
  const target = firstTarget();
  const params = { ...actionParams(action, target), ...formParams(body) };
  try {
    const result: unknown =
      (action.method ?? "GET") === "GET"
        ? await fetchDoc(
            props.connectionId,
            { routeId: action.routeId, params },
            targetContext(target),
          )
        : await runFormAction(
            props.connectionId,
            action.routeId,
            targetContext(target),
            actionBody(action, target),
            params,
            action.method ?? "POST",
          );
    const raw =
      result && typeof result === "object"
        ? (result as Record<string, unknown>).url
        : undefined;
    if (typeof raw === "string" && raw) {
      window.open(
        await resolveBrowserURL(raw),
        "_blank",
        "noopener,noreferrer",
      );
    }
    pending.value = null;
  } catch (e) {
    fail(action, e);
  } finally {
    busy.value = false;
    busyAction.value = null;
  }
}

function submitPending(body?: Record<string, unknown>): void {
  const action = pending.value;
  if (!action) return;
  if (opensPanel(action)) {
    pending.value = null;
    openPanel(action);
  } else if (action.open === "url") void openURL(action, body);
  else void execute(action, body);
}

function runOne(
  action: Action,
  target: ActionTarget,
  body?: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  return runFormAction(
    props.connectionId,
    action.routeId,
    targetContext(target),
    actionBody(action, target, body),
    actionParams(action, target),
    action.method ?? "POST",
  ) as Promise<Record<string, unknown>>;
}

async function executeBulk(
  action: Action,
  targets: ActionTarget[],
  body?: Record<string, unknown>,
): Promise<void> {
  const { succeeded, failed } = await runBulk(targets, (t) =>
    runOne(action, t, body),
  );
  const total = targets.length;
  if (failed.length === 0) {
    pending.value = null;
    toast.add({
      severity: "success",
      summary: `${action.label}: ${total} items succeeded.`,
      life: 4000,
    });
  } else {
    const names = failed
      .slice(0, 3)
      .map(
        (f) => `${targetLabel(action, f.target) || "item"}: ${f.error.message}`,
      )
      .join("\n");
    const more = failed.length > 3 ? `\n…and ${failed.length - 3} more` : "";
    error.value = `${failed.length} of ${total} failed.`;
    toast.add({
      severity: succeeded.length ? "warn" : "error",
      summary: `${action.label}: ${succeeded.length} of ${total} succeeded`,
      detail: names + more,
      life: 8000,
    });
    if (succeeded.length) pending.value = null;
  }
  if (succeeded.length) emit("done", action);
}

async function execute(
  action: Action,
  body?: Record<string, unknown>,
): Promise<void> {
  busy.value = true;
  busyAction.value = action.id;
  error.value = null;
  const targets = actionTargets();
  try {
    if (targets.length > 1) {
      await executeBulk(action, targets, body);
      return;
    }
    const target = targets[0] ?? firstTarget();
    const result = await runOne(action, target, body);
    pending.value = null;
    toast.add({
      severity: "success",
      summary: `${confirmHeader(action, [target])} succeeded.`,
      life: 4000,
    });
    emit("done", action, result);
  } catch (e) {
    fail(action, e);
  } finally {
    busy.value = false;
    busyAction.value = null;
  }
}

function cancelPending(): void {
  pending.value = null;
  error.value = null;
}

const pendingTarget = computed(() => firstTarget());
const pendingConfirm = computed(() => {
  const action = pending.value;
  if (!action) return null;
  const targets = actionTargets();
  const phrase = confirmPhrase(action, targets);
  return {
    header: confirmHeader(action, targets),
    message: confirmMessage(action, targets),
    phrase,
    tone: confirmTone(action, phrase),
    targets:
      targets.length > 1
        ? targets.map((t) => targetLabel(action, t)).filter(Boolean)
        : [],
    dangerous: isDangerous(action),
  };
});
</script>

<template>
  <div class="flex min-w-0 flex-wrap items-center gap-2">
    <template
      v-for="unit in layout.visible"
      :key="unit.kind === 'menu' ? unit.key : unit.action.id"
    >
      <Button
        v-if="unit.kind === 'button'"
        v-tooltip.bottom="iconOnly(unit.action) ? unit.action.label : undefined"
        type="button"
        size="small"
        :severity="toneFor(unit.action).severity"
        :variant="toneFor(unit.action).variant"
        :disabled="!isEnabled(unit.action) || busyAction === unit.action.id"
        :aria-label="unit.action.label"
        :label="iconOnly(unit.action) ? undefined : unit.action.label"
        @click="isEnabled(unit.action) && trigger(unit.action)"
      >
        <template v-if="unit.action.icon" #icon>
          <AppIcon
            :icon="unit.action.icon"
            :size="iconOnly(unit.action) ? 16 : 15"
            :loading="busyAction === unit.action.id"
          />
        </template>
      </Button>

      <template v-else>
        <Button
          type="button"
          size="small"
          :severity="groupTone(unit.actions)"
          variant="outlined"
          :aria-label="unit.label"
          aria-haspopup="true"
          @click="toggleMenu(unit.key, $event)"
        >
          <span>{{ unit.label }}</span>
          <AppIcon
            :icon="{ type: 'lucide', value: 'chevron-down' }"
            :size="14"
          />
        </Button>
        <Menu
          :ref="(el) => setMenu(unit.key, el)"
          :model="menuModel(unit.actions)"
          popup
        >
          <template #item="{ item, props: ip }">
            <a
              v-bind="ip.action"
              class="flex items-center gap-2 px-3 py-1.5 text-xs"
              :class="[
                riskMenuClass(item.action.risk),
                item.disabled ? 'pointer-events-none opacity-40' : '',
              ]"
            >
              <AppIcon
                v-if="item.action.icon"
                :icon="item.action.icon"
                :size="15"
              />
              <span>{{ item.label }}</span>
            </a>
          </template>
        </Menu>
      </template>
    </template>

    <template v-if="layout.overflow.length">
      <Button
        v-tooltip.bottom="'More actions'"
        type="button"
        size="small"
        severity="secondary"
        variant="outlined"
        aria-label="More actions"
        aria-haspopup="true"
        @click="toggleMenu('__more__', $event)"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'ellipsis' }" :size="16" />
        <AppIcon :icon="{ type: 'lucide', value: 'chevron-down' }" :size="14" />
      </Button>
      <Menu
        :ref="(el) => setMenu('__more__', el)"
        :model="menuModel(layout.overflow)"
        popup
      >
        <template #item="{ item, props: ip }">
          <a
            v-bind="ip.action"
            class="flex items-center gap-2 px-3 py-1.5 text-xs"
            :class="[
              riskMenuClass(item.action.risk),
              item.disabled ? 'pointer-events-none opacity-40' : '',
            ]"
          >
            <AppIcon
              v-if="item.action.icon"
              :icon="item.action.icon"
              :size="15"
            />
            <span>{{ item.label }}</span>
          </a>
        </template>
      </Menu>
    </template>

    <ActionConfirmDialog
      ref="confirmDialog"
      :action="pending"
      :busy="busy"
      :error="error"
      :connection-id="connectionId"
      :resource="pendingTarget.resource"
      :record="pendingTarget.record"
      :target-count="actionTargets().length"
      :view="pendingConfirm"
      @submit="submitPending"
      @cancel="cancelPending"
    />
  </div>
</template>
