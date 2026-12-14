<script setup lang="ts">
import {
  computed,
  onMounted,
  onUnmounted,
  ref,
  useTemplateRef,
  watch,
} from "vue";
import { RouterLink, RouterView, useRoute, useRouter } from "vue-router";
import { useMediaQuery, useStorage } from "@vueuse/core";
import Button from "primevue/button";
import Drawer from "primevue/drawer";
import { useConnectionsStore } from "../stores/connections";
import { useConnectionSessionsStore } from "../stores/connectionSessions";
import { useConnectionDialogsStore } from "../stores/connectionDialogs";
import { useWorkspaceStore } from "../stores/workspace";
import { useLiveSessionLifecycle } from "../composables/useLiveSessionLifecycle";
import {
  useToastClearance,
  useToastHeadroom,
} from "../composables/useToastClearance";
import { useDockedBand } from "../composables/useDockedBand";
import { useRecentConnections } from "../composables/useRecentConnections";
import { useKeymap } from "../composables/useKeymap";
import { useTheme } from "../composables/useTheme";
import { usePaletteState } from "../composables/usePaletteState";
import { useCatalogRefresh } from "../composables/useCatalogRefresh";
import { useConnectionGone } from "../composables/useConnectionGone";
import { usePreferencesState } from "../stores/preferences";
import LiveKeepAlive from "../panels/core/LiveKeepAlive";
import AppIcon from "./AppIcon.vue";
import AppLogo from "./AppLogo.vue";
import AppSidebar from "./shell/AppSidebar.vue";
import ConnectionFormDialog from "./ConnectionFormDialog.vue";
import CommandPalette from "./palette/CommandPalette.vue";
import ShortcutsDialog from "./palette/ShortcutsDialog.vue";
import {
  MAX_HIDDEN_STATEFUL_TABS,
  useKeptTabNotices,
} from "../panels/core/useKeptTabNotices";
import {
  rememberDrawerOpener,
  returnDrawerFocus,
} from "@/primevue/overlayFocus";

const conns = useConnectionsStore();
const connectionSessions = useConnectionSessionsStore();
const dialogs = useConnectionDialogsStore();
const route = useRoute();
const router = useRouter();
const theme = useTheme();

const error = ref<string | null>(null);

onMounted(async () => {
  connectionSessions.start();
  if (conns.loaded) return;
  try {
    await conns.load();
  } catch (e) {
    error.value = (e as Error).message;
  }
});

onUnmounted(() => connectionSessions.stop());

useCatalogRefresh();
useConnectionGone();

const ws = useWorkspaceStore();
useLiveSessionLifecycle();
useRecentConnections().track();
// A connection's workspace stays mounted exactly while its session is live, so
// hidden terminals and streams survive navigation and a disconnect tears the
// whole workspace down.
const liveWorkspacePaths = computed(() =>
  ws.connectedOrder.map(
    (id) => router.resolve({ name: "connection", params: { id } }).path,
  ),
);

const workspaceNotices = useKeptTabNotices("connections");

// Wide screens keep the user's choice; below 1280px the sidebar is a rail that
// opens over the content unless the user pinned it open, and phones get a
// drawer instead.
const sidebarCollapsed = useStorage("shellcn:sidebar:collapsed", false);
const compact = useMediaQuery("(max-width: 1279.98px)");
const mobile = useMediaQuery("(max-width: 767.98px)");
const overlayOpen = ref(false);
const drawerOpen = ref(false);
const preferences = usePreferencesState();
const pinned = computed(() => preferences.values.value.sidebarPinned);

const railed = computed(() =>
  compact.value ? !(pinned.value || overlayOpen.value) : sidebarCollapsed.value,
);
const overlaid = computed(
  () => compact.value && !railed.value && !pinned.value,
);

function setCollapsed(value: boolean): void {
  if (!compact.value) {
    sidebarCollapsed.value = value;
    return;
  }
  if (value && pinned.value) preferences.update({ sidebarPinned: false });
  overlayOpen.value = !value;
}

function setPinned(value: boolean): void {
  preferences.update({ sidebarPinned: value });
  overlayOpen.value = false;
}

function toggleSidebar(): void {
  if (mobile.value) drawerOpen.value = !drawerOpen.value;
  else setCollapsed(!railed.value);
}

watch(
  () => route.fullPath,
  () => {
    overlayOpen.value = false;
    drawerOpen.value = false;
  },
);

const { paletteOpen, shortcutsOpen } = usePaletteState();

// Toasts rise above the bottom row of every page, where pagers, status bars
// and panel footers sit, so none of them needs to register on its own. The
// row is measured from the open panel's docked controls, which grow with zoom.
const content = useTemplateRef<HTMLElement>("content");
useToastClearance(content, { band: useDockedBand(content, 48) });
useToastHeadroom(useTemplateRef<HTMLElement>("mobileHeader"));

useKeymap({
  palette: () => (paletteOpen.value = !paletteOpen.value),
  shortcuts: () => (shortcutsOpen.value = true),
  toggleSidebar,
  toggleTree: () => {
    if (route.name === "connection")
      ws.toggleTreeSidebar(String(route.params.id));
  },
});

const paletteHooks = {
  showShortcuts: () => (shortcutsOpen.value = true),
  toggleSidebar,
  toggleTheme: () => theme.toggle(),
};

async function onConnectionSaved(payload: {
  id: string;
  created: boolean;
}): Promise<void> {
  dialogs.close();
  if (payload.created) {
    await router.push({ name: "connection", params: { id: payload.id } });
  }
}
</script>

<template>
  <div
    class="flex h-full flex-col bg-surface-0 text-surface-700 md:flex-row dark:bg-surface-950 dark:text-surface-200"
  >
    <header
      v-if="mobile"
      ref="mobileHeader"
      class="flex shrink-0 items-center gap-2 border-b border-surface-200 bg-surface-50 px-2 py-1.5 dark:border-surface-800 dark:bg-surface-900"
    >
      <Button
        text
        rounded
        severity="secondary"
        aria-label="Open navigation"
        :aria-expanded="drawerOpen"
        aria-controls="app-nav-drawer"
        @click="drawerOpen = true"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'menu' }" :size="18" />
      </Button>
      <RouterLink
        :to="{ name: 'home' }"
        class="flex min-w-0 items-center gap-2 font-semibold text-surface-900 dark:text-surface-0"
      >
        <AppLogo :size="24" class="shrink-0 text-primary-600" />
        <span class="truncate">ShellCN</span>
      </RouterLink>
      <Button
        text
        rounded
        severity="secondary"
        class="ml-auto"
        aria-label="Search everything"
        @click="paletteOpen = true"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'search' }" :size="18" />
      </Button>
    </header>

    <Drawer
      v-if="mobile"
      id="app-nav-drawer"
      v-model:visible="drawerOpen"
      position="left"
      :show-header="false"
      :pt="{
        root: 'fixed top-0 left-0 z-50 flex h-dvh w-[85vw] max-w-[20rem] flex-col overflow-hidden border-r border-surface-200 bg-surface-50 shadow-2xl dark:border-surface-800 dark:bg-surface-900',
        content: 'min-h-0 flex-1 overflow-hidden',
        transition: {
          enterFromClass: '-translate-x-full',
          enterActiveClass:
            'transition-transform duration-200 ease-out motion-reduce:transition-none',
          enterToClass: 'translate-x-0',
          leaveFromClass: 'translate-x-0',
          leaveActiveClass:
            'transition-transform duration-150 ease-in motion-reduce:transition-none',
          leaveToClass: '-translate-x-full',
          onBeforeEnter: rememberDrawerOpener,
          onAfterLeave: returnDrawerFocus,
        },
      }"
      aria-label="Navigation"
    >
      <aside
        class="h-full bg-surface-50 dark:bg-surface-900"
        aria-label="Sidebar"
      >
        <AppSidebar
          :collapsed="false"
          :can-collapse="false"
          :error="error"
          @palette="paletteOpen = true"
        />
      </aside>
    </Drawer>

    <div
      v-else
      class="relative w-14 shrink-0"
      :class="compact && !pinned ? '' : 'contents'"
    >
      <aside
        class="flex h-full shrink-0 flex-col border-r border-surface-200 bg-surface-50 transition-[width] duration-200 motion-reduce:transition-none dark:border-surface-800 dark:bg-surface-900"
        :class="[
          railed ? 'w-14' : 'w-64',
          overlaid ? 'absolute inset-y-0 left-0 z-40 shadow-2xl' : '',
        ]"
        aria-label="Sidebar"
        data-test="app-sidebar"
      >
        <AppSidebar
          :collapsed="railed"
          :error="error"
          :pinnable="compact"
          :pinned="pinned"
          @update:collapsed="setCollapsed"
          @update:pinned="setPinned"
          @palette="paletteOpen = true"
        />
      </aside>
      <div
        v-if="overlaid"
        class="fixed inset-0 z-30 bg-surface-950/20"
        aria-hidden="true"
        @click="overlayOpen = false"
      />
    </div>

    <main ref="content" class="min-h-0 min-w-0 flex-1 overflow-hidden">
      <RouterView v-slot="{ Component }">
        <LiveKeepAlive
          :active-key="Component ? route.path : null"
          :keys="liveWorkspacePaths"
          :max-stateful="MAX_HIDDEN_STATEFUL_TABS"
          @limit="workspaceNotices.onLimit"
        >
          <component :is="Component" :key="route.path" />
        </LiveKeepAlive>
      </RouterView>
    </main>

    <ConnectionFormDialog
      :visible="dialogs.visible"
      :connection-id="dialogs.editId"
      :preset-protocol="dialogs.protocol"
      @update:visible="(v) => (dialogs.visible = v)"
      @saved="onConnectionSaved"
    />
    <CommandPalette v-model:visible="paletteOpen" :hooks="paletteHooks" />
    <ShortcutsDialog v-model:visible="shortcutsOpen" />
  </div>
</template>
