import { computed, ref, shallowRef, type Ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { fetchPage } from "@/api/dataSource";
import { useAuthStore } from "@/stores/auth";
import { useConnectionsStore } from "@/stores/connections";
import { useConnectionStatusStore } from "@/stores/connectionStatus";
import { useConnectionDialogsStore } from "@/stores/connectionDialogs";
import { useConnectionSessionsStore } from "@/stores/connectionSessions";
import { usePaletteActionStore } from "@/stores/paletteAction";
import { useRecentConnections } from "@/composables/useRecentConnections";
import { useWorkspaceStore } from "@/stores/workspace";
import { useConnectionCommands } from "@/composables/useConnectionCommands";
import { environmentMeta } from "../identity/environment";
import {
  detailView,
  listView,
  refSubtitle,
  viewForGroup,
} from "@/panels/tree/treeNavigation";
import { isVisible } from "@/panels/form/condition";
import { Layout } from "@/types/projection";
import type {
  Action,
  ConnectionSummary,
  PluginProjection,
  TreeNode,
} from "@/types/projection";
import { shortcutKeys } from "@/composables/keymap";
import { isActionEnabled, isActionShown } from "@/panels/shared/actionRules";
import { PaletteGroup, type PaletteItem } from "./paletteSearch";

const RESOURCE_PAGE = 100;

export interface PaletteHooks {
  showShortcuts: () => void;
  toggleSidebar: () => void;
  toggleTheme: () => void;
}

export function usePaletteItems(open: Ref<boolean>, hooks: PaletteHooks) {
  const route = useRoute();
  const router = useRouter();
  const auth = useAuthStore();
  const conns = useConnectionsStore();
  const status = useConnectionStatusStore();
  const ws = useWorkspaceStore();
  const sessions = useConnectionSessionsStore();
  const dialogs = useConnectionDialogsStore();
  const actionRunner = usePaletteActionStore();
  const commands = useConnectionCommands();
  const recents = useRecentConnections();

  const activeId = computed(() =>
    route.name === "connection" ? String(route.params.id) : null,
  );
  const active = computed(() =>
    activeId.value ? conns.byId(activeId.value) : undefined,
  );
  const projection = computed<PluginProjection | undefined>(() =>
    active.value ? conns.projections[active.value.protocol] : undefined,
  );
  const connected = computed(() =>
    activeId.value ? ws.isConnected(activeId.value) : false,
  );

  const resourceNodes = shallowRef<{ group: string; node: TreeNode }[]>([]);
  const loadingResources = ref(false);
  let loadedFor = "";

  async function loadResources(): Promise<void> {
    const id = activeId.value;
    const proj = projection.value;
    if (
      !id ||
      !proj ||
      !connected.value ||
      proj.layout !== Layout.SidebarTree
    ) {
      resourceNodes.value = [];
      return;
    }
    if (loadedFor === id) return;
    loadedFor = id;
    loadingResources.value = true;
    const groups = (proj.tree ?? []).filter((g) => g.source?.routeId);
    const pages = await Promise.allSettled(
      groups.map((g) =>
        fetchPage<TreeNode>(id, g.source!, {}, { limit: RESOURCE_PAGE }),
      ),
    );
    if (activeId.value !== id) return;
    resourceNodes.value = pages.flatMap((page, i) =>
      page.status === "fulfilled"
        ? page.value.items.map((node) => ({ group: groups[i]!.label, node }))
        : [],
    );
    loadingResources.value = false;
  }

  function reset(): void {
    loadedFor = "";
    resourceNodes.value = [];
    loadingResources.value = false;
  }

  function connectionItem(
    c: ConnectionSummary,
    group: PaletteItem["group"],
  ): PaletteItem {
    const env = environmentMeta(c.environment);
    return {
      id: `${group}:conn:${c.id}`,
      group,
      label: c.name,
      detail: [
        env?.short,
        conns.pluginTitle(c.protocol),
        ws.isConnected(c.id) ? "live" : "",
      ]
        .filter(Boolean)
        .join(" · "),
      icon: c.icon,
      keywords: `${c.protocol} ${c.environment ?? ""} ${c.favorite ? "favourite favorite" : ""}`,
      boost: (c.favorite ? 2 : 0) + (ws.isConnected(c.id) ? 1 : 0),
      run: () => commands.open(c.id),
    };
  }

  const connectionItems = computed(() =>
    conns.connections.map((c) => connectionItem(c, PaletteGroup.Connections)),
  );

  const recentItems = computed(() =>
    recents.ids.value
      .map((id) => conns.byId(id))
      .filter(
        (c): c is ConnectionSummary => Boolean(c) && c!.id !== activeId.value,
      )
      .slice(0, 5)
      .map((c) => connectionItem(c, PaletteGroup.Recent)),
  );

  const navigateItems = computed<PaletteItem[]>(() => {
    const id = activeId.value;
    const proj = projection.value;
    if (!id || !proj || !connected.value) return [];
    if (proj.layout === Layout.SidebarTree) {
      return (proj.tree ?? []).flatMap((g) => {
        const target = viewForGroup(g, proj.resources ?? []);
        if (!target) return [];
        return [
          {
            id: `nav:group:${g.key}`,
            group: PaletteGroup.Navigate,
            label: g.label,
            detail: active.value?.name,
            icon: g.icon,
            run: () => {
              ws.openPreviewView(id, {
                ...target,
                restored: target.kind === "detail",
              });
            },
          },
        ];
      });
    }
    const config = active.value?.config ?? {};
    return (proj.tabs ?? [])
      .filter((t) => isVisible(t.visibleWhen, config))
      .map((t) => ({
        id: `nav:tab:${t.key}`,
        group: PaletteGroup.Navigate,
        label: t.label,
        detail: active.value?.name,
        icon: t.icon,
        run: () => ws.setActiveTab(id, t.key),
      }));
  });

  const resourceItems = computed<PaletteItem[]>(() => {
    const id = activeId.value;
    const proj = projection.value;
    if (!id || !proj) return [];
    const resources = proj.resources ?? [];
    return resourceNodes.value.flatMap(({ group, node }) => {
      const listRes = node.resourceKind
        ? resources.find((r) => r.kind === node.resourceKind)
        : undefined;
      const ref = node.ref;
      if (!listRes && !(ref && resources.some((r) => r.kind === ref.kind))) {
        return [];
      }
      return [
        {
          id: `res:${group}:${node.key}`,
          group: PaletteGroup.Resources,
          label: node.label,
          detail: ref ? `${group} · ${refSubtitle(ref)}` : group,
          icon: node.icon,
          run: () => {
            if (listRes) {
              ws.openPreviewView(id, listView(listRes, node.listParams));
            } else if (ref) {
              ws.openPreviewView(id, {
                ...detailView(ref, node.data),
                restored: true,
              });
            }
          },
        },
      ];
    });
  });

  const actionItems = computed<PaletteItem[]>(() => {
    const id = activeId.value;
    const proj = projection.value;
    if (!id || !proj || !connected.value) return [];
    const byId = new Map((proj.actions ?? []).map((a) => [a.id, a]));
    return (
      (proj.headerActions ?? [])
        .map((aid) => byId.get(aid))
        .filter((a): a is Action => Boolean(a))
        // The same rule the header bar applies to its single, record-less target.
        .filter(
          (a) =>
            !status.blockedReason(id, a.routeId) &&
            isActionShown(a, 1, []) &&
            isActionEnabled(a, []),
        )
        .map((a) => ({
          id: `action:${a.id}`,
          group: PaletteGroup.Actions,
          label: a.label,
          detail: active.value?.name,
          icon: a.icon,
          keywords: a.risk,
          run: () => actionRunner.request(id, a),
        }))
    );
  });

  const commandItems = computed<PaletteItem[]>(() => {
    const list: PaletteItem[] = [];
    const lucide = (value: string) => ({ type: "lucide" as const, value });
    const c = active.value;
    if (c) {
      if (!connected.value) {
        list.push({
          id: "cmd:connect",
          group: PaletteGroup.Commands,
          label: `Connect to ${c.name}`,
          icon: lucide("play"),
          boost: 3,
          run: () => void sessions.connect(c.id, false),
        });
      } else {
        list.push({
          id: "cmd:disconnect",
          group: PaletteGroup.Commands,
          label: `Disconnect ${c.name}`,
          icon: lucide("unplug"),
          run: () => commands.disconnect(c.id),
        });
      }
      list.push({
        id: "cmd:favorite",
        group: PaletteGroup.Commands,
        label: c.favorite
          ? `Remove ${c.name} from favourites`
          : `Add ${c.name} to favourites`,
        icon: lucide("star"),
        keywords: "favorite pin star",
        run: () => commands.toggleFavorite(c),
      });
      if (c.canManage) {
        list.push({
          id: "cmd:edit",
          group: PaletteGroup.Commands,
          label: `Edit ${c.name}…`,
          icon: lucide("pencil"),
          keywords: "settings configure",
          run: () => dialogs.openEdit(c.id),
        });
      }
      if (c.owned && auth.canCreate) {
        list.push({
          id: "cmd:duplicate",
          group: PaletteGroup.Commands,
          label: `Duplicate ${c.name}`,
          icon: lucide("copy"),
          keywords: "clone copy",
          run: () => commands.duplicate(c),
        });
      }
    }
    if (auth.canCreate) {
      list.push({
        id: "cmd:new",
        group: PaletteGroup.Commands,
        label: "New connection…",
        icon: lucide("plus"),
        keywords: "add create",
        run: () => dialogs.openCreate(),
      });
    }
    const go = (name: string) => () => void router.push({ name });
    list.push(
      {
        id: "cmd:home",
        group: PaletteGroup.Commands,
        label: "Go to home",
        icon: lucide("house"),
        keywords: "dashboard start",
        run: go("home"),
      },
      {
        id: "cmd:credentials",
        group: PaletteGroup.Commands,
        label: "Go to credentials",
        icon: lucide("key"),
        keywords: "secrets keys passwords",
        run: go("credentials"),
      },
      {
        id: "cmd:recordings",
        group: PaletteGroup.Commands,
        label: "Go to recordings",
        icon: lucide("video"),
        run: go("recordings"),
      },
      {
        id: "cmd:settings",
        group: PaletteGroup.Commands,
        label: "Open settings",
        icon: lucide("settings"),
        keywords: "preferences options",
        run: go("settings"),
      },
      {
        id: "cmd:theme",
        group: PaletteGroup.Commands,
        label: "Toggle light / dark theme",
        icon: lucide("sun-moon"),
        keywords: "appearance dark light mode",
        run: hooks.toggleTheme,
      },
      {
        id: "cmd:sidebar",
        group: PaletteGroup.Commands,
        label: "Toggle sidebar",
        icon: lucide("panel-left"),
        shortcut: shortcutKeys().sidebar,
        run: hooks.toggleSidebar,
      },
      {
        id: "cmd:shortcuts",
        group: PaletteGroup.Commands,
        label: "Keyboard shortcuts",
        icon: lucide("keyboard"),
        keywords: "help keys hotkeys",
        shortcut: "?",
        run: hooks.showShortcuts,
      },
    );
    return list;
  });

  const items = computed<PaletteItem[]>(() =>
    open.value
      ? [
          ...recentItems.value,
          ...navigateItems.value,
          ...connectionItems.value,
          ...resourceItems.value,
          ...actionItems.value,
          ...commandItems.value,
        ]
      : [],
  );

  return { items, loadResources, loadingResources, reset };
}
