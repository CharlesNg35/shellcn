<script setup lang="ts">
import type { PanelEmits } from "../core/types";
import { NavigateTarget, rowRef } from "@/types/projection";
import { computed, nextTick, ref, useId, watch } from "vue";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import Message from "primevue/message";
import { interpolate } from "@/api/dataSource";
import type {
  Action,
  DetailView as DetailViewSpec,
  Row,
} from "@/types/projection";
import AppIcon from "@/components/AppIcon.vue";
import PanelHost from "../core/PanelHost.vue";
import LiveKeepAlive from "../core/LiveKeepAlive";
import { isRebuildablePanel } from "../core/panelRetention";
import { useActionSuccess } from "../core/actionSuccess";
import { resolvedPanelConfig, resolvedPanelType } from "../core/variants";
import ActionBar from "../shared/ActionBar.vue";
import StatusBadge from "../shared/StatusBadge.vue";
import { isEmptyValue } from "../shared/severity";
import { actionsByIds } from "../shared/actionRules";
import { useShortViewport } from "@/composables/useShortViewport";
import { isVisible } from "../form/condition";
import { provideCloseScope } from "../core/closeGuard";
import { reportHeldState } from "../core/heldState";
import { useCloseGuardsStore } from "@/stores/closeGuards";

const props = defineProps<{
  connectionId: string;
  detail: DetailViewSpec;
  // The resource's detail-header action IDs (resolved against `actions`).
  detailActionIds?: string[];
  row: Row;
  actions: Action[];
  pinned?: boolean;
  closeScope?: string;
  // The object was deleted on the server; its last state stays on screen.
  gone?: boolean;
}>();
provideCloseScope(() => props.closeScope);
const emit = defineEmits<PanelEmits>();

const resource = computed(() => rowRef(props.row) ?? null);
const visibleTabs = computed(() =>
  props.detail.tabs.filter((tab) => isVisible(tab.visibleWhen, props.row)),
);
function initialTab(): string {
  const key = props.detail.defaultTab;
  if (key && visibleTabs.value.some((tab) => tab.key === key)) return key;
  return visibleTabs.value[0]?.key ?? "";
}

const activeTab = ref(initialTab());

watch(
  () => rowRef(props.row)?.uid,
  () => {
    activeTab.value = initialTab();
  },
);

watch(
  () => [
    props.detail.defaultTab,
    visibleTabs.value.map((tab) => tab.key).join("\0"),
  ],
  () => {
    if (!visibleTabs.value.some((tab) => tab.key === activeTab.value)) {
      activeTab.value = initialTab();
    }
  },
);

const title = computed(() => {
  const t = props.detail.header.title;
  if (!t) return resource.value?.name ?? "";
  try {
    return interpolate(t, { resource: resource.value });
  } catch {
    return resource.value?.name ?? t;
  }
});

const status = computed(() => {
  const f = props.detail.header.statusField;
  return f ? props.row[f] : undefined;
});

// Tab panels render through KeepAlive, so the tabs point at this container.
const tabPanelId = `${useId()}-tabpanel`;

const current = computed(() =>
  visibleTabs.value.find((t) => t.key === activeTab.value),
);

function tabCacheKey(tabKey: string): string {
  return `${props.connectionId}:${rowRef(props.row)?.uid}:${tabKey}`;
}
const tabCacheKeys = computed(() =>
  visibleTabs.value.map((tab) => tabCacheKey(tab.key)),
);
const rebuildableTabKeys = computed(
  () =>
    new Set(
      visibleTabs.value
        .filter((tab) =>
          isRebuildablePanel(
            resolvedPanelType(tab, props.row),
            resolvedPanelConfig(tab, props.row),
          ),
        )
        .map((tab) => tabCacheKey(tab.key)),
    ),
);
const closeGuards = useCloseGuardsStore();
// A rebuildable tab is let go of only while nothing in this view is guarded
// (the guard's scope is the whole view).
const isRebuildableTab = (key: string) =>
  rebuildableTabKeys.value.has(key) &&
  !(props.closeScope && closeGuards.isGuarded(props.closeScope));
const activeTabCacheKey = computed(() =>
  current.value ? tabCacheKey(current.value.key) : null,
);
const visitedTabKeys = ref(new Set<string>());
watch(
  () => activeTabCacheKey.value,
  (key) => {
    if (key) visitedTabKeys.value = new Set([...visitedTabKeys.value, key]);
  },
  { immediate: true },
);
reportHeldState(
  () => props.closeScope,
  () =>
    [...visitedTabKeys.value].some(
      (key) =>
        tabCacheKeys.value.includes(key) && !rebuildableTabKeys.value.has(key),
    ),
);

const currentPanel = computed(() =>
  current.value ? resolvedPanelType(current.value, props.row) : undefined,
);

const currentConfig = computed(() =>
  current.value ? resolvedPanelConfig(current.value, props.row) : {},
);

const short = useShortViewport();
const mergedHeader = computed(
  () => short.value && visibleTabs.value.length > 1,
);

const headerActions = computed(() =>
  actionsByIds(props.actions, props.detailActionIds ?? []),
);

const actionSuccess = useActionSuccess({
  connectionId: () => props.connectionId,
  tabs: visibleTabs,
  resolvePanel: (tab) => resolvedPanelType(tab, props.row),
  selectTab: (key) => {
    activeTab.value = key;
  },
  context: () => ({ resource: resource.value }),
});

// An action that returns to the list removed this resource (a dropped
// database, a terminated session): the view leaves before the workspace is
// invalidated, so nothing refetches a resource that no longer exists.
async function onActionDone(
  action: Action,
  result?: Record<string, unknown>,
): Promise<void> {
  if (action.onSuccess?.navigate === NavigateTarget.List) {
    emit("actionDone", action, result);
    await nextTick();
    await actionSuccess.run(action, result);
    return;
  }
  await actionSuccess.run(action, result);
  emit("actionDone", action, result);
}

// An action run from a table inside a tab acts on that table's row, not on
// this resource, so it never navigates this view away.
function onPanelActionDone(
  action: Action,
  result?: Record<string, unknown>,
): Promise<void> {
  if (!action.onSuccess?.navigate) return onActionDone(action, result);
  return onActionDone(
    { ...action, onSuccess: { ...action.onSuccess, navigate: undefined } },
    result,
  );
}
</script>

<template>
  <div class="flex h-full flex-col">
    <header
      v-if="!mergedHeader"
      class="border-b border-surface-200 px-5 py-3 dark:border-surface-800"
    >
      <div class="flex items-center justify-between gap-3">
        <div
          class="flex min-w-[min(12rem,100%)] shrink-[1000] grow items-center gap-2"
        >
          <h2
            class="truncate text-base font-semibold text-surface-900 dark:text-surface-0"
            :title="title"
          >
            {{ title }}
          </h2>
          <StatusBadge
            v-if="!isEmptyValue(status)"
            class="shrink-0"
            :value="status"
            :severities="detail.header.severities"
          />
        </div>
        <ActionBar
          v-if="headerActions.length"
          fit
          label="Resource actions"
          :connection-id="connectionId"
          :actions="headerActions"
          :resource="resource"
          :record="row"
          @done="onActionDone"
        />
      </div>
    </header>
    <Message
      v-if="gone"
      severity="warn"
      class="mx-5 mt-3"
      data-test="detail-gone"
      >This resource no longer exists on the server.</Message
    >

    <!-- A lone tab needs no tab bar — render just its panel below. On a
         short screen the title and actions join the tab row. -->
    <div v-if="visibleTabs.length > 1" class="flex min-w-0 items-center">
      <h2
        v-if="mergedHeader"
        class="max-w-[35%] shrink-0 truncate pr-2 pl-4 text-sm font-semibold text-surface-900 dark:text-surface-0"
        :title="title"
      >
        {{ title }}
      </h2>
      <StatusBadge
        v-if="mergedHeader && !isEmptyValue(status)"
        class="mr-2 shrink-0"
        :value="status"
        :severities="detail.header.severities"
      />
      <Tabs
        class="min-w-0 flex-1"
        :value="activeTab"
        scrollable
        @update:value="activeTab = String($event)"
      >
        <TabList>
          <Tab
            v-for="tab in visibleTabs"
            :key="tab.key"
            :value="tab.key"
            :pt="{ root: { 'aria-controls': tabPanelId } }"
            :pt-options="{ mergeProps: true }"
          >
            <AppIcon :icon="tab.icon" :size="14" />
            {{ tab.label }}
          </Tab>
        </TabList>
      </Tabs>
      <ActionBar
        v-if="mergedHeader && headerActions.length"
        class="shrink-0 px-2"
        folded
        :connection-id="connectionId"
        :actions="headerActions"
        :resource="resource"
        :record="row"
        @done="onActionDone"
      />
    </div>

    <!-- KeepAlive (not lazy TabPanels) so a resource's console/logs stay alive
         when switching between its detail tabs. -->
    <div
      :id="tabPanelId"
      class="min-h-0 flex-1 overflow-hidden"
      :role="visibleTabs.length > 1 ? 'tabpanel' : undefined"
      :aria-label="visibleTabs.length > 1 ? current?.label : undefined"
    >
      <LiveKeepAlive
        :active-key="activeTabCacheKey"
        :keys="tabCacheKeys"
        :disposable="isRebuildableTab"
      >
        <PanelHost
          v-if="current && activeTabCacheKey"
          :key="activeTabCacheKey"
          :panel-instance-key="activeTabCacheKey"
          :title="`${title} · ${current.label}`"
          :pinned="pinned"
          :panel="currentPanel ?? current.panel"
          :connection-id="connectionId"
          :source="current.source"
          :config="currentConfig"
          :resource="resource"
          :record="row"
          :actions="actions"
          @action-done="onPanelActionDone"
          @select="emit('select', $event)"
        />
      </LiveKeepAlive>
    </div>
  </div>
</template>
