<script setup lang="ts">
import { rowRef } from "@/types/projection";
import { computed, ref } from "vue";
import Button from "primevue/button";
import Menu from "primevue/menu";
import {
  RiskLevel,
  type Action,
  type ResourceIdentity,
  type Row,
} from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import ActionConfirmDialog from "./ActionConfirmDialog.vue";
import {
  actionTone,
  isActionEnabled,
  isActionShown,
  primaryActionId,
  riskMenuClass,
} from "./actionRules";
import { uniqueTargets, type ActionTarget } from "./actionTarget";
import { useActionRunner } from "./useActionRunner";
import { useBlockedRoutes } from "./useBlockedRoutes";
import { useActionFit } from "./actionFit";
import { useRovingFocus } from "@/composables/useRovingFocus";

const props = withDefaults(
  defineProps<{
    connectionId: string;
    actions: Action[];
    resource?: ResourceIdentity | null;
    record?: Row | null;
    // panel is the resource the hosting panel shows (${panel.*} in actions).
    panel?: ResourceIdentity | null;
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
    // fit keeps the bar on one row in the room its host leaves it, moving
    // what does not fit into the overflow menu.
    fit?: boolean;
    label?: string;
  }>(),
  {
    label: "Actions",
    primary: false,
    folded: false,
    fit: false,
    resource: null,
    record: null,
    panel: undefined,
    resources: null,
    records: null,
    scope: null,
    maxInline: 5,
  },
);

function actionTargets(): ActionTarget[] {
  if (props.records?.length) {
    return props.records.map((record, index) => ({
      resource: props.resources?.[index] ?? rowRef(record) ?? null,
      record,
    }));
  }
  if (props.resources?.length) {
    return props.resources.map((resource) => ({ resource, record: null }));
  }
  if (props.resource || props.record) {
    return [
      {
        resource: props.resource ?? rowRef(props.record) ?? null,
        record: props.record ?? null,
      },
    ];
  }
  return [];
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

const runner = useActionRunner({
  connectionId: () => props.connectionId,
  scope: () => props.scope,
  // Without an explicit panel, the bar's own resource is the panel's (a
  // toolbar or a detail header).
  panel: () => (props.panel === undefined ? props.resource : props.panel),
  onDone: (action, result) => emit("done", action, result),
});
const { busyAction } = runner;

type RenderUnit =
  | { kind: "button"; action: Action }
  | { kind: "menu"; key: string; label: string; actions: Action[] };

const blockedRoutes = useBlockedRoutes(() => props.connectionId);
const shownActions = computed(() => {
  const count = uniqueTargets(actionTargets()).length;
  return props.actions.filter(
    (action) =>
      blockedRoutes.offers(action) &&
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

const inlineLayout = computed<{ visible: RenderUnit[]; overflow: Action[] }>(
  () => {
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
  },
);

function unitKey(unit: RenderUnit): string {
  return unit.kind === "menu" ? unit.key : unit.action.id;
}

const root = ref<HTMLElement | null>(null);
const fitKeys = computed(() => inlineLayout.value.visible.map(unitKey));
const fitter = useActionFit(
  root,
  fitKeys,
  () => props.fit,
  () => inlineLayout.value.overflow.length > 0,
);

const roving = useRovingFocus(root, "[data-fit-key], [data-fit-more]", {
  orientation: "horizontal",
});

const layout = computed<{ visible: RenderUnit[]; overflow: Action[] }>(() => {
  const { visible, overflow } = inlineLayout.value;
  const count = fitter.count.value;
  if (count >= visible.length) return inlineLayout.value;
  const folded = visible
    .slice(count)
    .flatMap((u) => (u.kind === "menu" ? u.actions : [u.action]));
  return {
    visible: visible.slice(0, count),
    overflow: [...folded, ...overflow],
  };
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

interface PopupMenu {
  toggle: (event: Event) => void;
  show: (event: Event) => void;
}
const menus = ref(new Map<string, PopupMenu>());
function setMenu(key: string, el: unknown): void {
  if (el) menus.value.set(key, el as PopupMenu);
  else menus.value.delete(key);
}
function toggleMenu(key: string, event: Event): void {
  menus.value.get(key)?.toggle(event);
}
// A menu button opens its menu with ArrowDown (WAI-ARIA menu button).
function openMenu(key: string, event: KeyboardEvent): void {
  event.preventDefault();
  menus.value.get(key)?.show(event);
}

function trigger(action: Action): void {
  runner.run(action, actionTargets());
}
</script>

<template>
  <div
    ref="root"
    role="toolbar"
    :aria-label="label"
    class="flex min-w-0 items-center gap-2"
    :class="fit ? 'flex-nowrap justify-end' : 'flex-wrap'"
    :style="fitter.style.value"
    @keydown="roving.onKeydown"
    @focusin="roving.onFocusin"
  >
    <template v-for="unit in layout.visible" :key="unitKey(unit)">
      <Button
        v-if="unit.kind === 'button'"
        v-tooltip.bottom="iconOnly(unit.action) ? unit.action.label : undefined"
        :data-fit-key="unitKey(unit)"
        :class="{ 'shrink-0': fit }"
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
          :data-fit-key="unitKey(unit)"
          :class="{ 'shrink-0': fit }"
          type="button"
          size="small"
          :severity="groupTone(unit.actions)"
          variant="outlined"
          :aria-label="unit.label"
          aria-haspopup="true"
          @click="toggleMenu(unit.key, $event)"
          @keydown.down="openMenu(unit.key, $event)"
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
        data-fit-more
        class="shrink-0"
        type="button"
        size="small"
        severity="secondary"
        variant="outlined"
        aria-label="More actions"
        aria-haspopup="true"
        @click="toggleMenu('__more__', $event)"
        @keydown.down="openMenu('__more__', $event)"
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
      :ref="runner.bindDialog"
      :action="runner.pending.value"
      :busy="runner.busy.value"
      :error="runner.error.value"
      :connection-id="connectionId"
      :resource="runner.first.value.resource"
      :record="runner.first.value.record"
      :view="runner.view.value"
      @submit="runner.submit"
      @input="runner.setInput"
      @cancel="runner.cancel"
    />
  </div>
</template>
