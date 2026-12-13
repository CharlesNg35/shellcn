import { computed, ref, shallowRef } from "vue";
import { useToast } from "primevue/usetoast";
import { fetchDoc, resolveBody, runFormAction } from "@/api/dataSource";
import type { Action, Row } from "@/types/projection";
import { useDialogOpener } from "../core/closeGuard";
import { useDockStore, type DockItem } from "@/stores/dock";
import { confirmTone, isDangerous, needsConfirmation } from "./actionRules";
import {
  confirmHeader,
  confirmMessage,
  confirmPhrase,
  recordIdentity,
  targetLabel,
  type ActionTarget,
} from "./actionTarget";
import type { ConfirmView } from "./ActionConfirmDialog.vue";
import { runBulk } from "./runBulk";

export type { ActionTarget };

export interface ActionRunnerOptions {
  connectionId: () => string;
  scope?: () => Record<string, string> | null | undefined;
  onDone?: (action: Action, result?: Record<string, unknown>) => void;
}

export function targetOf(record: Row): ActionTarget {
  return { resource: record.ref ?? null, record };
}

// useActionRunner runs manifest actions against explicit targets: it opens
// panels, asks for confirmation or input, runs single and bulk calls and
// reports the outcome. The caller renders ActionConfirmDialog from `pending`.
export function useActionRunner(opts: ActionRunnerOptions) {
  const toast = useToast();
  const dock = useDockStore();
  const openDialog = useDialogOpener();

  const pending = shallowRef<Action | null>(null);
  const targets = shallowRef<ActionTarget[]>([]);
  const busy = ref(false);
  const error = ref<string | null>(null);

  const first = computed<ActionTarget>(
    () => targets.value[0] ?? { resource: null, record: null },
  );
  const targetName = computed(() => {
    const action = pending.value;
    return action ? targetLabel(action, first.value) : "";
  });
  const view = computed<ConfirmView | null>(() => {
    const action = pending.value;
    if (!action) return null;
    const list = targets.value;
    const phrase = confirmPhrase(action, list);
    return {
      header: confirmHeader(action, list),
      message: confirmMessage(action, list),
      phrase,
      tone: confirmTone(action, phrase),
      targets:
        list.length > 1
          ? list.map((t) => targetLabel(action, t)).filter(Boolean)
          : [],
      dangerous: isDangerous(action),
    };
  });

  function params(action: Action, t: ActionTarget): Record<string, string> {
    const base = { ...(opts.scope?.() ?? {}) };
    if (action.params) return { ...base, ...action.params };
    const ref = t.resource;
    if (!ref) return base;
    const out: Record<string, string> = {
      ...base,
      kind: ref.kind,
      name: ref.name,
      uid: ref.uid,
    };
    if (ref.namespace) out.namespace = ref.namespace;
    if (ref.scope) out.scope = ref.scope;
    return out;
  }

  function dockItem(action: Action): DockItem {
    const t = first.value;
    const p = params(action, t);
    const identity =
      t.resource?.uid ||
      (t.record ? recordIdentity(t.record) : null) ||
      Object.keys(p)
        .sort()
        .map((k) => `${k}=${p[k]}`)
        .join("&") ||
      "connection";
    return {
      id: `${action.id}:${identity}`,
      title: t.resource?.name
        ? `${t.resource.name} · ${action.label}`
        : action.label,
      icon: action.icon,
      panel: action.panel as string,
      source: { routeId: action.routeId, method: action.method, params: p },
      config: action.config,
      resource: t.resource,
      record: t.record,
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
    if (action.open === "dialog")
      void openDialog(opts.connectionId(), dockItem(action));
    else dock.open(opts.connectionId(), dockItem(action));
  }

  function body(
    action: Action,
    t: ActionTarget,
    form?: Record<string, unknown>,
  ): Record<string, unknown> {
    const templated = action.body
      ? resolveBody(action.body, { resource: t.resource, record: t.record })
      : {};
    return { ...templated, ...(form ?? {}) };
  }

  function runOne(
    action: Action,
    t: ActionTarget,
    form?: Record<string, unknown>,
  ): Promise<Record<string, unknown>> {
    return runFormAction(
      opts.connectionId(),
      action.routeId,
      { resource: t.resource, record: t.record },
      body(action, t, form),
      params(action, t),
      action.method ?? "POST",
    ) as Promise<Record<string, unknown>>;
  }

  function fail(action: Action, e: unknown): void {
    error.value = (e as Error).message;
    toast.add({
      severity: "error",
      summary: `${action.label} failed`,
      detail: error.value,
      life: 6000,
    });
  }

  async function openURL(action: Action): Promise<void> {
    const t = first.value;
    try {
      const result: unknown =
        (action.method ?? "GET") === "GET"
          ? await fetchDoc(
              opts.connectionId(),
              { routeId: action.routeId, params: params(action, t) },
              { resource: t.resource, record: t.record },
            )
          : await runOne(action, t);
      const url = (result as Record<string, unknown> | null)?.url;
      if (typeof url === "string" && url)
        window.open(url, "_blank", "noopener,noreferrer");
      pending.value = null;
    } catch (e) {
      fail(action, e);
    }
  }

  async function execute(
    action: Action,
    form?: Record<string, unknown>,
  ): Promise<void> {
    busy.value = true;
    error.value = null;
    const list = targets.value;
    try {
      if (list.length > 1) {
        const { succeeded, failed } = await runBulk(list, (t) =>
          runOne(action, t, form),
        );
        const severity = failed.length
          ? succeeded.length
            ? "warn"
            : "error"
          : "success";
        toast.add({
          severity,
          summary: `${action.label}: ${succeeded.length} of ${list.length} succeeded`,
          detail: failed
            .slice(0, 3)
            .map(
              (f) =>
                `${targetLabel(action, f.target) || "item"}: ${f.error.message}`,
            )
            .join("\n"),
          life: failed.length ? 8000 : 4000,
        });
        if (succeeded.length) {
          pending.value = null;
          opts.onDone?.(action);
        } else error.value = `${failed.length} of ${list.length} failed.`;
        return;
      }
      const result = await runOne(action, first.value, form);
      pending.value = null;
      toast.add({
        severity: "success",
        summary: `${confirmHeader(action, [first.value])} succeeded.`,
        life: 4000,
      });
      opts.onDone?.(action, result);
    } catch (e) {
      fail(action, e);
    } finally {
      busy.value = false;
    }
  }

  function run(action: Action, on: ActionTarget[]): void {
    targets.value = on;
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
    if (action.open === "url") void openURL(action);
    else void execute(action);
  }

  function submit(form?: Record<string, unknown>): void {
    const action = pending.value;
    if (!action) return;
    if (opensPanel(action)) {
      pending.value = null;
      openPanel(action);
    } else if (action.open === "url") void openURL(action);
    else void execute(action, form);
  }

  function cancel(): void {
    pending.value = null;
    error.value = null;
  }

  return {
    pending,
    targets,
    first,
    targetName,
    view,
    busy,
    error,
    run,
    submit,
    cancel,
  };
}

export type ActionRunner = ReturnType<typeof useActionRunner>;
