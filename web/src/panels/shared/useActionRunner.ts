import { rowRef } from "@/types/projection";
import { computed, ref, shallowRef } from "vue";
import { useToast } from "primevue/usetoast";
import { ApiError } from "@/api/client";
import { errorKind } from "@/api/errorKind";
import { ITEM, nounFor } from "@/lib/plural";
import { fetchDoc, resolveBody, runFormAction } from "@/api/dataSource";
import { resolveBrowserURL } from "@/api/proxy";
import type { Action, ResourceIdentity, Row } from "@/types/projection";
import { useConnectionsStore } from "@/stores/connections";
import { useDialogOpener } from "../core/closeGuard";
import { useDockStore, type DockItem } from "@/stores/dock";
import { confirmTone, isDangerous, needsConfirmation } from "./actionRules";
import {
  confirmHeader,
  confirmMessage,
  confirmPhrase,
  isCritical,
  recordIdentity,
  selectionTitle,
  targetLabel,
  uniqueTargets,
  type ActionTarget,
  type ConfirmContext,
} from "./actionTarget";
import {
  forgetBulkResult,
  keepBulkResult,
  showBulkResult,
  type BulkResult,
} from "./bulkResult";
import { withAction } from "@/composables/toastAction";
import type { ConfirmView } from "./ActionConfirmDialog.vue";
import { runBulk, type BulkFailure } from "./runBulk";
import { isOutcome, previewOutcome } from "./previewOutcome";
import { PREVIEW_IDS_KEY } from "./useActionPreview";

export type { ActionTarget };

export interface ActionRunnerOptions {
  connectionId: () => string;
  scope?: () => Record<string, string> | null | undefined;
  // panel is the resource the hosting panel shows, reachable from every
  // action as ${panel.*} (a row action's ${resource.*} is the row).
  panel?: () => ResourceIdentity | null | undefined;
  onDone?: (action: Action, result?: Record<string, unknown>) => void;
}

interface FieldErrorSink {
  showErrors: (fields: ApiError["fields"]) => void;
}

export function targetOf(record: Row): ActionTarget {
  return { resource: rowRef(record) ?? null, record };
}

// formParams turns an input form's scalar values into query params, for
// actions that open something (a URL) rather than post a body.
export function formParams(
  body?: Record<string, unknown>,
): Record<string, string> {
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

const LISTED_FAILURES = 3;

// nameOf keeps every target listed, so a bulk list always matches its count.
function nameOf(
  action: Action,
  t: ActionTarget,
  index: number,
  ctx: ConfirmContext = {},
): string {
  return targetLabel(action, t, ctx) || `Item ${index + 1}`;
}

// The gateway holds a critical request that came without the typed
// confirmation (the manifest changed, or the dialog judged it not critical).
function confirmationRequired(e: unknown): boolean {
  return e instanceof ApiError && e.status === 428;
}

function opensPanel(action: Action): boolean {
  return Boolean(
    action.panel && (action.open === "dock" || action.open === "dialog"),
  );
}

// useActionRunner is the one executor for manifest actions, shared by the
// action bar and the row menus: it opens panels, asks for confirmation or
// input, runs single and bulk calls, opens URLs through the proxy origin and
// reports the outcome. The host renders ActionConfirmDialog from its state and
// binds the dialog with bindDialog so server field errors land on the form.
export function useActionRunner(opts: ActionRunnerOptions) {
  const toast = useToast();
  const dock = useDockStore();
  const openDialog = useDialogOpener();
  const connections = useConnectionsStore();

  const pending = shallowRef<Action | null>(null);
  const targets = shallowRef<ActionTarget[]>([]);
  const busy = ref(false);
  const busyAction = ref<string | null>(null);
  const error = ref<string | null>(null);
  // The values typed into the pending action's form so far, which drive
  // ${input.*} and a criticalWhen condition while the dialog is open.
  const form = shallowRef<Record<string, unknown>>({});
  const optionLabels = shallowRef<Record<string, string>>({});
  let dialog: FieldErrorSink | null = null;

  const first = computed<ActionTarget>(
    () => targets.value[0] ?? { resource: null, record: null },
  );
  function confirmContext(action: Action): ConfirmContext {
    const conn = connections.byId(opts.connectionId());
    return {
      input: body(action, first.value, form.value),
      option: optionLabels.value,
      connection: conn
        ? { id: conn.id, name: conn.name, protocol: conn.protocol }
        : null,
    };
  }

  const view = computed<ConfirmView | null>(() => {
    const action = pending.value;
    if (!action) return null;
    const list = targets.value;
    const ctx = confirmContext(action);
    const phrase = confirmPhrase(action, list, ctx);
    const critical = isCritical(action, ctx.input);
    const many = list.length > 1;
    return {
      header: confirmHeader(action, list, ctx),
      button: many ? selectionTitle(action, list.length) : action.label,
      countHelp:
        many && phrase
          ? `Enter the number of selected ${nounFor(list.length, action.noun)}.`
          : "",
      message: confirmMessage(action, list, ctx),
      phrase,
      tone: confirmTone(action, phrase),
      targets:
        list.length > 1 ? list.map((t, i) => nameOf(action, t, i, ctx)) : [],
      dangerous: isDangerous(action),
      critical,
    };
  });

  function setInput(
    values: Record<string, unknown>,
    labels: Record<string, string> = {},
  ): void {
    form.value = values;
    optionLabels.value = labels;
  }

  function bindDialog(el: unknown): void {
    dialog = (el as FieldErrorSink | null) ?? null;
  }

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

  function body(
    action: Action,
    t: ActionTarget,
    form?: Record<string, unknown>,
  ): Record<string, unknown> {
    const templated = action.body
      ? resolveBody(action.body, {
          resource: t.resource,
          record: t.record,
          panel: t.panel,
        })
      : {};
    return { ...templated, ...(form ?? {}) };
  }

  function dockKey(action: Action): string {
    const t = first.value;
    if (t.resource?.uid) return t.resource.uid;
    const identity = t.record ? recordIdentity(t.record) : null;
    if (identity) return identity;
    const p = params(action, t);
    const sig = Object.keys(p)
      .sort()
      .map((k) => `${k}=${p[k]}`)
      .join("&");
    return sig || "connection";
  }

  // A panel opened on a resource is titled by its name; one opened on a plain
  // row (a key, a setting) by the action's declared target, so two open
  // dialogs never look alike.
  function panelTitle(action: Action, t: ActionTarget): string {
    const name =
      t.resource?.name || (action.target ? targetLabel(action, t) : "");
    return name ? `${name} · ${action.label}` : action.label;
  }

  function dockItem(action: Action, form?: Record<string, unknown>): DockItem {
    const t = first.value;
    const ref = t.resource;
    const inputs = action.promptInput ? formParams(form) : {};
    const inputKey = Object.keys(inputs)
      .sort()
      .map((k) => `${k}=${inputs[k]}`)
      .join("&");
    return {
      id: `${action.id}:${dockKey(action)}${inputKey ? `?${inputKey}` : ""}`,
      title: panelTitle(action, t),
      icon: action.icon,
      panel: action.panel as string,
      source: {
        routeId: action.routeId,
        method: action.method,
        params: { ...params(action, t), ...inputs },
      },
      config: action.config,
      resource: ref,
      record: t.record,
      requiresConfirm: action.requiresConfirm || action.critical || undefined,
      critical: action.critical || undefined,
    };
  }

  function openPanel(action: Action, form?: Record<string, unknown>): void {
    if (action.open === "dialog")
      void openDialog(opts.connectionId(), dockItem(action, form));
    else dock.open(opts.connectionId(), dockItem(action, form));
  }

  function runOne(
    action: Action,
    t: ActionTarget,
    form?: Record<string, unknown>,
    confirmation?: string,
  ): Promise<Record<string, unknown>> {
    return runFormAction(
      opts.connectionId(),
      action.routeId,
      { resource: t.resource, record: t.record, panel: t.panel },
      body(action, t, form),
      params(action, t),
      action.method ?? "POST",
      { confirmation, heldByCaller: true },
    ) as Promise<Record<string, unknown>>;
  }

  // confirmedPhrase is what the dialog asked the person to type: the count of
  // the listed ids for a previewed confirm, else the view's phrase.
  function confirmedPhrase(
    action: Action,
    form?: Record<string, unknown>,
  ): string | undefined {
    const phrase = view.value?.phrase;
    if (!phrase) return undefined;
    const ids = action.preview ? form?.[PREVIEW_IDS_KEY] : undefined;
    return Array.isArray(ids) ? String(ids.length) : phrase;
  }

  // askAgain reopens the dialog as critical on the targets the gateway held,
  // so the person types the phrase and the retry carries it.
  function askAgain(action: Action, held: ActionTarget[], e: unknown): void {
    targets.value = held;
    pending.value = { ...action, critical: true };
    error.value = (e as Error).message;
  }

  function fail(action: Action, e: unknown): void {
    const message = (e as Error).message;
    error.value = message;
    if (e instanceof ApiError && e.fields.length) dialog?.showErrors(e.fields);
    toast.add({
      severity: "error",
      summary: `${action.label} failed`,
      detail: message,
      life: 6000,
    });
  }

  function start(action: Action): void {
    busy.value = true;
    busyAction.value = action.id;
    error.value = null;
  }
  function finish(): void {
    busy.value = false;
    busyAction.value = null;
  }

  async function openURL(
    action: Action,
    form?: Record<string, unknown>,
  ): Promise<void> {
    start(action);
    const t = first.value;
    const p = { ...params(action, t), ...formParams(form) };
    const ctx = { resource: t.resource, record: t.record, panel: t.panel };
    try {
      const result: unknown =
        (action.method ?? "GET") === "GET"
          ? await fetchDoc(
              opts.connectionId(),
              { routeId: action.routeId, params: p },
              ctx,
            )
          : await runFormAction(
              opts.connectionId(),
              action.routeId,
              ctx,
              body(action, t),
              p,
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
      finish();
    }
  }

  function reportBulk(
    action: Action,
    list: ActionTarget[],
    succeeded: number,
    failed: BulkFailure<ActionTarget>[],
  ): void {
    const total = list.length;
    const title = selectionTitle(action, total);
    if (failed.length === 0) {
      pending.value = null;
      toast.add({
        severity: "success",
        summary: `${title}: all succeeded.`,
        life: 4000,
      });
    } else {
      const errors = new Map(failed.map((f) => [f.target, f.error]));
      const result: BulkResult = {
        connectionId: opts.connectionId(),
        title,
        noun: action.noun ?? ITEM,
        outcomes: list.map((t, i) => {
          const e = errors.get(t);
          return {
            name: nameOf(action, t, i),
            error: e?.message,
            kind: e ? errorKind(e) : undefined,
          };
        }),
      };
      const lines = result.outcomes
        .filter((o) => o.error)
        .slice(0, LISTED_FAILURES)
        .map((o) => `${o.name}: ${o.error}`);
      if (failed.length > LISTED_FAILURES) {
        lines.push(`…and ${failed.length - LISTED_FAILURES} more`);
      }
      error.value = `${failed.length} of ${total} failed.`;
      keepBulkResult(result);
      toast.add(
        withAction(
          {
            severity: succeeded ? "warn" : "error",
            summary: `${title}: ${succeeded} of ${total} succeeded`,
            detail: lines.join("\n"),
            life: 10000,
          },
          { label: "View details", run: () => showBulkResult(result) },
        ),
      );
      if (succeeded) pending.value = null;
    }
    if (succeeded) opts.onDone?.(action);
  }

  async function executeBulk(
    action: Action,
    list: ActionTarget[],
    form?: Record<string, unknown>,
    confirmation?: string,
  ): Promise<void> {
    const { succeeded, failed } = await runBulk(list, (t) =>
      runOne(action, t, form, confirmation),
    );
    const held = failed.filter((f) => confirmationRequired(f.error));
    if (held.length === 0) {
      reportBulk(action, list, succeeded.length, failed);
      return;
    }
    const heldTargets = held.map((f) => f.target);
    const rest = list.filter((t) => !heldTargets.includes(t));
    if (rest.length) {
      reportBulk(
        action,
        rest,
        succeeded.length,
        failed.filter((f) => !held.includes(f)),
      );
    }
    askAgain(action, heldTargets, held[0].error);
  }

  function reportPreview(action: Action, raw: unknown): void {
    const report = previewOutcome(action, raw, opts.connectionId());
    const message = {
      severity: report.severity,
      summary: report.summary,
      detail: report.detail,
      life: report.result ? 10000 : 4000,
    };
    if (!report.result) {
      toast.add(message);
      return;
    }
    const result = report.result;
    keepBulkResult(result);
    toast.add(
      withAction(message, {
        label: "View details",
        run: () => showBulkResult(result),
      }),
    );
  }

  async function execute(
    action: Action,
    form?: Record<string, unknown>,
  ): Promise<void> {
    start(action);
    const list = targets.value;
    const confirmation = confirmedPhrase(action, form);
    try {
      if (list.length > 1) {
        await executeBulk(action, list, form, confirmation);
        return;
      }
      const t = first.value;
      const result = await runOne(action, t, form, confirmation);
      pending.value = null;
      if (action.preview || isOutcome(result)) reportPreview(action, result);
      else
        toast.add({
          severity: "success",
          summary: `${confirmHeader(action, [t])} succeeded.`,
          life: 4000,
        });
      opts.onDone?.(action, result);
    } catch (e) {
      if (confirmationRequired(e)) askAgain(action, list, e);
      else fail(action, e);
    } finally {
      finish();
    }
  }

  function run(action: Action, on: ActionTarget[]): void {
    forgetBulkResult();
    const panel = opts.panel?.() ?? null;
    targets.value = uniqueTargets(
      on.map((t) => ({ ...t, panel: t.panel ?? panel })),
    );
    form.value = {};
    optionLabels.value = {};
    error.value = null;
    if (opensPanel(action)) {
      if (
        (action.promptInput && action.input) ||
        action.requiresConfirm ||
        action.critical
      )
        pending.value = action;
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
      openPanel(action, form);
    } else if (action.open === "url") void openURL(action, form);
    else void execute(action, form);
  }

  function cancel(): void {
    pending.value = null;
    form.value = {};
    optionLabels.value = {};
    error.value = null;
  }

  return {
    pending,
    targets,
    first,
    view,
    busy,
    busyAction,
    error,
    bindDialog,
    setInput,
    run,
    submit,
    cancel,
  };
}

export type ActionRunner = ReturnType<typeof useActionRunner>;
