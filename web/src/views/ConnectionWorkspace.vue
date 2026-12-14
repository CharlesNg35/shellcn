<script setup lang="ts">
import { rowRef, type ResourceIdentity } from "@/types/projection";
import { computed, ref, useId, useTemplateRef, watch } from "vue";
import { useTabHost } from "../composables/useTabHost";
import { useRouter } from "vue-router";
import {
  PresenceState,
  useConnectionPresence,
} from "../composables/useConnectionPresence";
import { useRovingFocus } from "../composables/useRovingFocus";
import Tabs from "primevue/tabs";
import TabList from "primevue/tablist";
import Tab from "primevue/tab";
import Button from "primevue/button";
import Tag from "primevue/tag";
import { ApiError } from "../api/client";
import { connectionsApi } from "../api/connections";
import { clearGraphPositions } from "../stores/graphPositions";
import { trustConnectionIdentity } from "../api/connectionSession";
import { useConnectionsStore } from "../stores/connections";
import { useWorkspaceStore } from "../stores/workspace";
import { useConnectionSessionsStore } from "../stores/connectionSessions";
import { useConnectionStatusStore } from "../stores/connectionStatus";
import { clearStoredScope, useScopeStore } from "../stores/scope";
import { useNotify } from "../composables/useNotify";
import { useWorkspaceUrlSync } from "../composables/useWorkspaceUrlSync";
import { useFoldingBar } from "../composables/useFoldingBar";
import AppIcon from "../components/AppIcon.vue";
import RoleGate from "../components/RoleGate.vue";
import PluginUpdateBadge from "../components/PluginUpdateBadge.vue";
import PanelHost from "../panels/core/PanelHost.vue";
import { isRebuildablePanel } from "../panels/core/panelRetention";
import ActionBar from "../panels/shared/ActionBar.vue";
import ScopeBar from "../panels/shared/ScopeBar.vue";
import { provideNavigableKinds } from "../panels/core/navigable";
import EnrollPanel from "../panels/enroll/EnrollPanel.vue";
import ConnectPanel from "../panels/connect/ConnectPanel.vue";
import PanelError from "../panels/shared/PanelError.vue";
import Dialog from "primevue/dialog";
import TreeWorkspace from "../panels/tree/TreeWorkspace.vue";
import DashboardWorkspace from "../panels/dashboard/DashboardWorkspace.vue";
import DockPanel from "../panels/dock/DockPanel.vue";
import DockItemsHost from "../panels/dock/DockItemsHost.vue";
import WorkspaceSplit from "../panels/dock/WorkspaceSplit.vue";
import WorkspaceTabPanels from "../panels/dock/WorkspaceTabPanels.vue";
import {
  endPaneDrag,
  focusSidePane,
  startPaneDrag,
} from "../panels/dock/paneDrag";
import { focusAfterMove } from "../panels/dock/paneFocus";
import { useDockLayout } from "../panels/dock/useDockLayout";
import { useDockStore } from "../stores/dock";
import ConnectionFormDialog from "../components/ConnectionFormDialog.vue";
import ShareDialog from "../components/ShareDialog.vue";
import AiChatLauncher from "../components/AiChatLauncher.vue";
import { useConfirmAction } from "../composables/useConfirmAction";
import { recordingForStream } from "../composables/useRecordingControl";
import PaletteActionRunner from "../components/palette/PaletteActionRunner.vue";
import { useActionSuccess } from "../panels/core/actionSuccess";
import { providePanelConfigSchemas } from "../panels/core/config";
import { providePanelRecordingResolver } from "../panels/core/recording";
import {
  resolvedPanelConfig,
  resolvedPanelType,
} from "../panels/core/variants";
import { isVisible } from "../panels/form/condition";
import { Layout } from "../types/projection";
import type {
  Action,
  PluginProjection,
  Row,
  Tab as TabDef,
} from "../types/projection";
import { dialogRoot } from "../primevue/preset";
import {
  useCloseConfirm,
  useDisconnectConfirm,
} from "../panels/core/closeGuard";
import { closeScope, useCloseGuardsStore } from "../stores/closeGuards";
import { useShortViewport } from "../composables/useShortViewport";
import { useToastHeadroom } from "../composables/useToastClearance";

const props = defineProps<{ id: string }>();
const conns = useConnectionsStore();
const ws = useWorkspaceStore();
const dock = useDockStore();
const confirmClose = useCloseConfirm();
const scope = useScopeStore();
const dockState = computed(() => dock.state(props.id));
const connectionSessions = useConnectionSessionsStore();
const liveStatus = useConnectionStatusStore();
const router = useRouter();
const notify = useNotify();

const showEdit = ref(false);
const showShare = ref(false);
const { confirmDanger } = useConfirmAction();

const canManage = computed(() => connection.value?.canManage ?? false);
const canShare = computed(() => connection.value?.canShare ?? false);

function askDelete(): void {
  confirmDanger({
    header: "Delete connection",
    message: `Delete “${connection.value?.name ?? props.id}”? This cannot be undone.`,
    accept: onDelete,
  });
}

async function onDelete(): Promise<void> {
  try {
    const id = props.id;
    await connectionSessions.deleteConnection(id, () =>
      connectionsApi.remove(id),
    );
    clearGraphPositions(id);
    clearStoredScope(id);
    await router.push({ name: "home" });
    notify.success("Connection deleted");
    await conns.refresh();
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) {
      notify.error("Could not delete", e.message);
    }
  }
}

const projection = ref<PluginProjection | null>(null);
const connection = computed(() => conns.byId(props.id));
const connectionConfig = computed<Record<string, unknown>>(
  () => connection.value?.config ?? {},
);
const short = useShortViewport();

const connectionSubtitle = computed(() => {
  const title = projection.value?.title ?? connection.value?.protocol;
  return [title, connection.value?.transport].filter(Boolean).join(" · ");
});
providePanelConfigSchemas(
  computed(() => projection.value?.panelConfigSchemas ?? {}),
);
providePanelRecordingResolver((source) => {
  if (!projection.value || !source) return null;
  return recordingForStream(projection.value, connection.value, source.routeId);
});

provideNavigableKinds(
  computed(
    () => new Set((projection.value?.resources ?? []).map((r) => r.kind)),
  ),
);
const loading = ref(true);
const error = ref<string | null>(null);
const sessionConnecting = ref(false);
const showEnroll = ref(false);

const view = computed(() => ws.view(props.id));
const workspaceUrl = useWorkspaceUrlSync({
  connectionId: () => props.id,
  projection,
});

async function load(): Promise<void> {
  loading.value = true;
  error.value = null;
  projection.value = null;
  scope.configure(props.id, []);
  try {
    if (!conns.loaded) await conns.load();
    const c = conns.byId(props.id);
    if (!c) throw new Error(`Unknown connection "${props.id}".`);
    ws.open(props.id);
    const proj = await conns.projection(c.protocol);
    projection.value = proj;
    scope.configure(props.id, proj.scope ?? []);
    workspaceUrl.restoreFromUrl();
    const firstVisibleTab = proj.tabs?.find((tab) =>
      isVisible(tab.visibleWhen, c.config ?? {}),
    );
    const currentTab = ws.view(props.id).activeTab;
    const currentVisible = proj.tabs?.some(
      (tab) =>
        tab.key === currentTab && isVisible(tab.visibleWhen, c.config ?? {}),
    );
    if ((!currentTab || !currentVisible) && firstVisibleTab) {
      ws.setActiveTab(props.id, firstVisibleTab.key);
    }
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.id,
  () => {
    showEnroll.value = false;
    load();
  },
  { immediate: true },
);

const connected = computed(() => ws.isConnected(props.id));
const presence = useConnectionPresence(connection);
const presenceId = useId();
const agentOffline = computed(
  () => presence.state.value === PresenceState.Offline,
);
const connectTrust = computed(() => {
  const status = liveStatus.get(props.id);
  return status?.state === "error" ? status.trust : undefined;
});
const trusting = ref(false);

async function trustAndConnect(value: string): Promise<void> {
  trusting.value = true;
  try {
    await trustConnectionIdentity(props.id, value);
    notify.success(
      "Server identity trusted",
      "Connecting with the pinned identity.",
    );
    await connect();
  } catch (e) {
    notify.error("Could not trust the server", (e as Error).message);
  } finally {
    trusting.value = false;
  }
}

const connectCause = computed(() => liveStatus.get(props.id)?.cause);
const connectError = computed(() => {
  const status = liveStatus.get(props.id);
  return status?.state === "error"
    ? (status.reason ?? "Connection failed.")
    : "";
});

async function connect(): Promise<void> {
  showEnroll.value = false;
  sessionConnecting.value = true;
  try {
    await connectionSessions.connect(props.id, true);
  } finally {
    sessionConnecting.value = false;
  }
}

const confirmDisconnect = useDisconnectConfirm();

async function disconnect(): Promise<void> {
  await confirmDisconnect(props.id, async () => {
    try {
      await connectionSessions.disconnect(props.id);
    } catch (e) {
      notify.error("Could not close session", (e as Error).message);
    }
  });
}

const visibleTabs = computed(() =>
  (projection.value?.tabs ?? []).filter((tab) =>
    isVisible(tab.visibleWhen, connectionConfig.value),
  ),
);

const dockLayout = useDockLayout(() => props.id);
// Tabs moved to the side pane leave the workspace's tab bar while they are
// there; the bar offers a link to each instead.
const mainTabs = computed(() =>
  visibleTabs.value.filter((t) => !dockLayout.sideTabs.value.has(t.key)),
);
const sideTabs = computed(() =>
  visibleTabs.value.filter((t) => dockLayout.sideTabs.value.has(t.key)),
);
const sideActiveTab = computed(() => {
  const id = dockLayout.activeId("side");
  return dock.state(props.id).items.find((i) => i.id === id)?.tabKey;
});
const activeTab = computed(() =>
  mainTabs.value.find((t) => t.key === view.value.activeTab),
);
const tabPanelTarget = computed(() => `#${CSS.escape(tabPanelId)}`);
const rebuildableTabKeys = computed(
  () =>
    new Set(
      visibleTabs.value
        .filter((t) => isRebuildablePanel(tabPanel(t), tabConfig(t)))
        .map((t) => `${props.id}:${t.key}`),
    ),
);
const closeGuards = useCloseGuardsStore();
const isRebuildableTab = (key: string) =>
  rebuildableTabKeys.value.has(key) &&
  !closeGuards.isGuarded(
    closeScope("tab", props.id, key.slice(props.id.length + 1)),
  );

const resourceKinds = computed(
  () => new Set((projection.value?.resources ?? []).map((r) => r.kind)),
);

function tabConfig(tab: TabDef): Record<string, unknown> {
  return resolvedPanelConfig(tab, connectionConfig.value);
}

function tabPanel(tab: TabDef) {
  return resolvedPanelType(tab, connectionConfig.value);
}

const sideTabId = (key: string) => `tab:${key}`;

// Moves a workspace tab into the side pane: the same panel and session, shown
// there until the user returns it.
function openTabToSide(key: string): void {
  const tab = visibleTabs.value.find((t) => t.key === key);
  if (!tab?.source || !dockLayout.canSplit.value) return;
  dock.open(props.id, {
    id: sideTabId(tab.key),
    tabKey: tab.key,
    title: tab.label,
    icon: tab.icon,
    panel: tabPanel(tab),
    source: tab.source,
    config: tabConfig(tab),
    group: "side",
  });
  focusAfterMove(props.id, "side", sideTabId(tab.key));
}

function showSideTab(key: string): void {
  dock.activate(props.id, sideTabId(key));
  focusSidePane(props.id);
}

function selectTab(key: string): void {
  if (dockLayout.sideTabs.value.has(key)) showSideTab(key);
  else ws.setActiveTab(props.id, key);
}

function refSubtitle(ref: ResourceIdentity | undefined): string {
  return ref?.namespace ? `${ref.kind} / ${ref.namespace}` : (ref?.kind ?? "");
}

function openDetail(row: Row): void {
  const ref = rowRef(row);
  if (!ref || !resourceKinds.value.has(ref.kind)) return;
  ws.openPreviewView(props.id, {
    id: "detail:" + ref.uid,
    title: ref.name,
    subtitle: refSubtitle(ref),
    kind: "detail",
    ref,
    row,
  });
}

const actionSuccess = useActionSuccess({
  connectionId: () => props.id,
  tabs: visibleTabs,
  resolvePanel: tabPanel,
  selectTab,
});

const scopeFilters = computed(() => projection.value?.scope ?? []);

const headerActions = computed<Action[]>(() => {
  const ids = projection.value?.headerActions ?? [];
  const byId = new Map((projection.value?.actions ?? []).map((a) => [a.id, a]));
  return ids.map((id) => byId.get(id)).filter((a): a is Action => Boolean(a));
});

const titleEl = ref<HTMLElement | null>(null);
const headerEl = ref<HTMLElement | null>(null);
useToastHeadroom(headerEl);
const headerBarEl = ref<HTMLElement | null>(null);
const sessionBarEl = ref<HTMLElement | null>(null);
const sessionBar = useRovingFocus(sessionBarEl, "button", {
  orientation: "horizontal",
});
const { folded: headerFolded, remeasure: remeasureHeader } = useFoldingBar(
  titleEl,
  headerBarEl,
);
watch([headerActions, scopeFilters], remeasureHeader);

watch(
  mainTabs,
  (tabs) => {
    if (!tabs.length) return;
    if (!tabs.some((tab) => tab.key === view.value.activeTab)) {
      ws.setActiveTab(props.id, tabs[0].key);
    }
  },
  { flush: "post" },
);

// A tab returned from the side pane is shown where it lands; tabs that come
// back because the window got narrow leave the current tab alone.
watch(
  [dockLayout.sideTabs, dockLayout.canSplit],
  ([now, canSplit], [before, couldSplit]) => {
    if (!canSplit || !couldSplit) return;
    const returned = [...before].filter((key) => !now.has(key));
    const key = returned.at(-1);
    if (key && mainTabs.value.some((t) => t.key === key)) {
      ws.setActiveTab(props.id, key);
    }
  },
);

// A tab the plugin no longer offers cannot stay in the side pane.
watch(visibleTabs, (tabs) => {
  if (!projection.value) return;
  const keys = new Set(tabs.map((t) => t.key));
  for (const item of dock.state(props.id).items) {
    if (item.tabKey && !keys.has(item.tabKey)) dock.close(props.id, item.id);
  }
});

async function onActionDone(
  action: Action,
  result?: Record<string, unknown>,
): Promise<void> {
  await actionSuccess.run(action, result);
}
// Tab content is teleported into this container, so every tab points at it.
const tabPanelId = `${useId()}-tabpanel`;
const tabsPane = useTemplateRef<HTMLElement>("tabsPane");
useTabHost({
  tabs: () => mainTabs.value.map((t) => t.key),
  active: () => view.value.activeTab,
  activate: (key) => ws.setActiveTab(props.id, key),
  close: () => {},
  move: openTabToSide,
  el: () => tabsPane.value,
});
</script>

<template>
  <div class="@container flex h-full flex-col">
    <header
      ref="headerEl"
      class="flex items-center gap-3 border-b border-surface-200 px-5 dark:border-surface-800"
      :class="short ? 'py-1' : 'py-3'"
    >
      <div
        ref="titleEl"
        data-test="connection-title"
        class="flex min-w-0 flex-1 items-center gap-3"
      >
        <AppIcon
          :icon="connection?.icon ?? projection?.icon"
          :size="20"
          class="shrink-0 text-muted-color"
        />
        <div class="min-w-0">
          <h1
            class="truncate font-semibold text-surface-900 dark:text-surface-0"
            :title="
              short
                ? `${connection?.name ?? id} · ${connectionSubtitle}`
                : (connection?.name ?? id)
            "
          >
            {{ connection?.name ?? id }}
          </h1>
          <p
            v-if="!short"
            class="truncate text-xs text-muted-color"
            :title="connectionSubtitle"
          >
            {{ connectionSubtitle }}
          </p>
        </div>

        <RoleGate admin>
          <PluginUpdateBadge :protocol="connection?.protocol" />
        </RoleGate>
      </div>

      <div
        v-if="connected && (scopeFilters.length || headerActions.length)"
        ref="headerBarEl"
        data-test="connection-header-bar"
        class="flex shrink-0 items-center gap-3"
      >
        <ScopeBar
          v-if="scopeFilters.length"
          :connection-id="id"
          :scope="scopeFilters"
        />
        <span
          v-if="scopeFilters.length && headerActions.length"
          class="h-5 w-px bg-surface-200 dark:bg-surface-700"
        />
        <ActionBar
          v-if="headerActions.length"
          :connection-id="id"
          :actions="headerActions"
          :folded="headerFolded"
          label="Connection actions"
          class="flex-nowrap!"
          @done="onActionDone"
        />
        <PaletteActionRunner :connection-id="id" @done="onActionDone" />
      </div>

      <div
        ref="sessionBarEl"
        role="toolbar"
        aria-label="Connection"
        data-test="connection-session-bar"
        class="flex shrink-0 items-center justify-end gap-1"
        @keydown="sessionBar.onKeydown"
        @focusin="sessionBar.onFocusin"
      >
        <Tag
          v-if="agentOffline"
          :value="presence.label.value"
          severity="danger"
          rounded
          role="status"
          class="mr-1 shrink-0"
          data-test="agent-offline"
        >
          <template #icon>
            <AppIcon :icon="{ type: 'lucide', value: 'unplug' }" :size="14" />
          </template>
        </Tag>
        <Button
          v-if="connected"
          severity="secondary"
          size="small"
          :title="`${presence.label.value}. Close the live session`"
          aria-label="Disconnect"
          :aria-describedby="presenceId"
          class="mr-1"
          @click="disconnect"
        >
          <span
            class="h-1.5 w-1.5 rounded-full @max-[52rem]:hidden"
            :class="presence.dotClass.value"
            data-test="session-presence"
          />
          <AppIcon
            :icon="{ type: 'lucide', value: 'unplug' }"
            :size="14"
            class="hidden @max-[52rem]:inline"
          />
          <span :id="presenceId" class="sr-only">{{
            presence.label.value
          }}</span>
          <span class="@max-[52rem]:hidden">Disconnect</span>
        </Button>
        <AiChatLauncher
          :connection-id="id"
          :connected="connected"
          :ai-mode="connection?.aiMode"
        />
        <Button
          v-if="canShare"
          text
          rounded
          severity="secondary"
          title="Share"
          aria-label="Share connection"
          @click="showShare = true"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'users' }" :size="17" />
        </Button>
        <template v-if="canManage">
          <Button
            text
            rounded
            severity="secondary"
            title="Edit"
            aria-label="Edit connection"
            @click="showEdit = true"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'pencil' }" :size="17" />
          </Button>
          <Button
            text
            rounded
            severity="danger"
            title="Delete"
            aria-label="Delete connection"
            @click="askDelete()"
          >
            <AppIcon :icon="{ type: 'lucide', value: 'trash' }" :size="17" />
          </Button>
        </template>
      </div>
    </header>

    <div class="min-h-0 flex-1">
      <div
        v-if="loading"
        class="flex h-full items-center justify-center p-6 text-sm text-muted-color"
        role="status"
      >
        Loading workspace…
      </div>
      <PanelError v-else-if="error" :message="error" retryable @retry="load" />

      <EnrollPanel
        v-else-if="!connected && showEnroll"
        :connection-id="id"
        @online="showEnroll = false"
      />

      <ConnectPanel
        v-else-if="!connected"
        :connection-id="id"
        :connection="connection"
        :connecting="sessionConnecting"
        :error-message="connectError"
        :trust="connectTrust"
        :trusting="trusting"
        :error-cause="connectCause"
        :plugin-title="projection?.title"
        :can-edit="canManage"
        @trust="trustAndConnect"
        @connect="connect"
        @enroll="showEnroll = true"
        @edit="showEdit = true"
      />

      <div v-else-if="projection" class="flex h-full min-h-0 flex-col">
        <div class="min-h-0 flex-1 overflow-hidden">
          <WorkspaceSplit :connection-id="id" @drop-tab="openTabToSide">
            <!-- Flat tab layout. The tab bar is PrimeVue; content is rendered through
             KeepAlive (not PrimeVue's lazy TabPanels) so switching tabs HIDES a
             panel instead of destroying it — terminals/streams stay alive. -->
            <div
              v-if="projection.layout === Layout.Tabs"
              ref="tabsPane"
              tabindex="-1"
              data-test="workspace-tabs-pane"
              :data-connection="id"
              class="flex h-full min-w-0 flex-col focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-500/60"
            >
              <div
                class="flex min-w-0 shrink-0 items-center border-b border-surface-200 dark:border-surface-800"
              >
                <Tabs
                  class="min-w-0 flex-1 [&_[data-pc-name=tablist]]:border-b-0"
                  :value="view.activeTab ?? ''"
                  scrollable
                  @update:value="ws.setActiveTab(id, String($event))"
                >
                  <TabList>
                    <Tab
                      v-for="t in mainTabs"
                      :key="t.key"
                      :value="t.key"
                      :pt="{ root: { 'aria-controls': tabPanelId } }"
                      :pt-options="{ mergeProps: true }"
                      draggable="true"
                      @dragstart="
                        startPaneDrag($event, {
                          connectionId: id,
                          tabKey: t.key,
                        })
                      "
                      @dragend="endPaneDrag"
                    >
                      <AppIcon :icon="t.icon" :size="15" />
                      {{ t.label }}
                    </Tab>
                  </TabList>
                </Tabs>
                <Button
                  v-for="t in sideTabs"
                  :key="`side:${t.key}`"
                  type="button"
                  text
                  size="small"
                  severity="secondary"
                  class="mx-0.5 shrink-0"
                  :aria-label="`${t.label}, open in the side pane`"
                  :title="`${t.label} is open in the side pane`"
                  :data-test="`side-tab-link-${t.key}`"
                  @click="showSideTab(t.key)"
                >
                  <AppIcon :icon="t.icon" :size="14" />
                  <span class="text-xs">{{ t.label }}</span>
                  <AppIcon
                    :icon="{ type: 'lucide', value: 'panel-right' }"
                    :size="12"
                  />
                </Button>
                <Button
                  v-if="activeTab?.source && dockLayout.canSplit.value"
                  type="button"
                  text
                  rounded
                  severity="secondary"
                  size="small"
                  class="mx-1 shrink-0"
                  :aria-label="`Open ${activeTab.label} to the side`"
                  :title="`Open ${activeTab.label} to the side`"
                  data-test="tab-to-side"
                  @click="openTabToSide(activeTab.key)"
                >
                  <AppIcon
                    :icon="{ type: 'lucide', value: 'columns-2' }"
                    :size="14"
                  />
                </Button>
              </div>
              <div
                :id="tabPanelId"
                role="tabpanel"
                :aria-label="activeTab?.label"
                class="min-h-0 flex-1 overflow-hidden"
              >
                <p
                  v-if="!mainTabs.length"
                  class="p-6 text-sm text-muted-color"
                  data-test="all-tabs-in-side"
                >
                  Every tab is open in the side pane. Return one to show it
                  here.
                </p>
              </div>
            </div>

            <div
              v-else-if="projection.layout === Layout.Single && activeTab"
              class="h-full min-h-0 overflow-hidden"
            >
              <PanelHost
                :key="`${id}:${activeTab.key}`"
                :close-scope="closeScope('tab', id, activeTab.key)"
                :panel="tabPanel(activeTab)"
                :connection-id="id"
                :source="activeTab.source"
                :config="tabConfig(activeTab)"
                :actions="projection.actions ?? []"
                @action-done="onActionDone"
              />
            </div>

            <DashboardWorkspace
              v-else-if="projection.layout === Layout.Dashboard"
              :connection-id="id"
              :tabs="visibleTabs"
              :actions="projection.actions ?? []"
              :resolve-config="tabConfig"
              :resolve-panel="tabPanel"
              @action-done="onActionDone"
              @select="openDetail"
            />

            <TreeWorkspace
              v-else
              :connection-id="id"
              :tree="projection.tree ?? []"
              :resources="projection.resources ?? []"
              :actions="projection.actions ?? []"
              :default-node="projection.defaultNode"
            />
          </WorkspaceSplit>
        </div>

        <DockPanel
          v-if="dockLayout.items('bottom').length"
          :connection-id="id"
        />
        <DockItemsHost
          :connection-id="id"
          :actions="projection.actions ?? []"
        />
        <WorkspaceTabPanels
          v-if="projection.layout === Layout.Tabs"
          :connection-id="id"
          :connection-name="connection?.name ?? id"
          :tabs="visibleTabs"
          :main-target="tabPanelTarget"
          :main-active="activeTab?.key"
          :side-tabs="dockLayout.sideTabs.value"
          :side-active="sideActiveTab"
          :actions="projection.actions ?? []"
          :panel-of="tabPanel"
          :config-of="tabConfig"
          :rebuildable="isRebuildableTab"
          @action-done="onActionDone"
        />

        <Dialog
          :visible="!!dockState.dialog"
          modal
          :header="dockState.dialog?.title"
          :dismissable-mask="true"
          :pt="{
            root: dialogRoot('max-w-4xl'),
            content: 'min-h-0 overflow-hidden p-0',
          }"
          @update:visible="
            (v) =>
              !v &&
              confirmClose(closeScope('dialog', id, 'dialog'), () =>
                dock.closeDialog(id),
              )
          "
        >
          <div class="h-[60vh]">
            <PanelHost
              v-if="dockState.dialog"
              :close-scope="closeScope('dialog', id, 'dialog')"
              :panel="dockState.dialog.panel"
              :connection-id="id"
              :source="dockState.dialog.source"
              :config="dockState.dialog.config"
              :resource="dockState.dialog.resource"
              :record="dockState.dialog.record"
              :actions="projection.actions ?? []"
              @close="dock.closeDialog(id)"
            />
          </div>
        </Dialog>
      </div>
    </div>

    <ConnectionFormDialog v-model:visible="showEdit" :connection-id="id" />
    <ShareDialog
      v-model:visible="showShare"
      resource="connections"
      :resource-id="id"
      :resource-name="connection?.name ?? id"
      allow-manage
    />
  </div>
</template>
