import { rowRef } from "@/types/projection";
import { computed, ref, shallowRef } from "vue";
import { useToast } from "primevue/usetoast";
import { ApiError, type ConfirmPrompt } from "@/api/client";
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
  confirmConsequence,
  confirmMessage,
  confirmPhrase,
  identifiesTarget,
  isCritical,
  recordIdentity,
  selectionTitle,
  successSummary,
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
import { showOnceResult, takeShowOnce } from "./showOnce";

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

// The gateway holds a critical request until it carries the phrase the
// gateway derives from it; the prompt says what that phrase is.
function heldPrompt(e: unknown): ConfirmPrompt | null {
  return e instanceof ApiError && e.status === 428
    ? (e.confirmation ?? null)
    : null;
}

// namedContext adds the name a person knows a target by to the value the
// gateway asks for (a VM's id 104 reads "104 (web-prod)"). Only the entry the
// gateway marks as its target parameter is named, and only when that value is
// the acted-on row's own identity: a form field, or a parameter that is not
// the row (the node a backup is restored on), keeps its bare value. The
// phrase stays the gateway's.
function namedContext(
  prompt: ConfirmPrompt,
  name: string,
  target: ActionTarget,
): NonNullable<ConfirmPrompt["context"]> {
  const context = prompt.context ?? [];
  if (!name || name === prompt.expected) return context;
  return context.map((c) =>
    c.target === "param" &&
    c.value === prompt.expected &&
    identifiesTarget(target, c.value)
      ? { ...c, value: `${c.value} (${name})` }
      : c,
  );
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
  // held maps each target the gateway is holding to its prompt; the dialog
  // then asks for the gateway's phrase, never one computed here.
  const held = shallowRef<Map<ActionTarget, ConfirmPrompt> | null>(null);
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
    if (held.value) return heldView(action, held.value, list, ctx);
    const critical = isCritical(action, ctx.input);
    // A critical call's phrase comes only from the gateway, once it holds the
    // call; opening a panel sends no call, so that confirm stays here.
    const phrase =
      critical && !opensPanel(action) ? "" : confirmPhrase(action, list, ctx);
    const many = list.length > 1;
    return {
      header: confirmHeader(action, list, ctx),
      button: many ? selectionTitle(action, list.length) : action.label,
      countHelp:
        many && phrase
          ? `Enter the number of selected ${nounFor(list.length, action.noun)}.`
          : "",
      message: confirmMessage(action, list, ctx),
      consequence: confirmConsequence(action, list, ctx),
      reversible: Boolean(action.reversible),
      phrase,
      tone: confirmTone(action, phrase),
      targets:
        list.length > 1 ? list.map((t, i) => nameOf(action, t, i, ctx)) : [],
      dangerous: isDangerous(action),
      critical,
    };
  });

  function heldView(
    action: Action,
    prompts: Map<ActionTarget, ConfirmPrompt>,
    list: ActionTarget[],
    ctx: ConfirmContext,
  ): ConfirmView {
    const all = [...prompts.values()];
    const one = all.length === 1 ? all[0] : null;
    const count = one ? (one.count ?? 0) : all.length;
    const names = one
      ? (one.targets ?? [])
      : all.map((p) => p.targets?.[0] ?? p.expected);
    const label = one?.action ?? action.label;
    return {
      header: confirmHeader(action, list, ctx),
      button: action.label,
      countHelp: count ? `Enter the number of targets: ${count}.` : "",
      message: count
        ? `${label} acts on ${count} targets.`
        : confirmMessage(action, list, ctx) ||
          `${label} acts on ${one?.targets?.[0] ?? one?.expected}.`,
      consequence: confirmConsequence(action, list, ctx),
      reversible:
        Boolean(action.reversible) ||
        (all.length > 0 && all.every((p) => p.reversible)),
      phrase: one ? one.expected : String(all.length),
      held: true,
      context:
        one && !count
          ? namedContext(
              one,
              targetLabel(action, list[0] ?? {}, ctx),
              list[0] ?? {},
            )
          : [],
      targets: count ? names : [],
      dangerous: true,
      critical: true,
      tone: "danger",
    };
  }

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

  // askAgain keeps the dialog open on the targets the gateway held, now
  // asking for the gateway's phrase.
  // The typed step already says what the gateway asks for, so the 428's
  // message is not repeated as an error.
  function askAgain(
    action: Action,
    prompts: Map<ActionTarget, ConfirmPrompt>,
  ): void {
    targets.value = [...prompts.keys()];
    held.value = prompts;
    pending.value = action;
    error.value = null;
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
    form: Record<string, unknown> | undefined,
  ): void {
    const total = list.length;
    const title = selectionTitle(action, total);
    if (failed.length === 0) {
      pending.value = null;
      toast.add({
        severity: "success",
        summary: successSummary(action, list, { input: form }),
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
    form: Record<string, unknown> | undefined,
    confirmed: Map<ActionTarget, ConfirmPrompt> | null,
  ): Promise<void> {
    const { succeeded, failed } = await runBulk(list, (t) =>
      runOne(action, t, form, confirmed?.get(t)?.expected),
    );
    const prompts = new Map<ActionTarget, ConfirmPrompt>();
    for (const f of failed) {
      const prompt = heldPrompt(f.error);
      if (prompt) prompts.set(f.target, prompt);
    }
    if (prompts.size === 0 || confirmed) {
      reportBulk(action, list, succeeded.length, failed, form);
      return;
    }
    const rest = list.filter((t) => !prompts.has(t));
    if (rest.length) {
      reportBulk(
        action,
        rest,
        succeeded.length,
        failed.filter((f) => !prompts.has(f.target)),
        form,
      );
    }
    askAgain(action, prompts);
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
    // A retry after the gateway held the call sends each target the phrase
    // the gateway gave for it, once the person typed what the dialog showed.
    const confirmed = held.value;
    held.value = null;
    try {
      if (list.length > 1) {
        await executeBulk(action, list, form, confirmed);
        return;
      }
      const t = first.value;
      const raw = await runOne(action, t, form, confirmed?.get(t)?.expected);
      pending.value = null;
      const { secrets, rest } = takeShowOnce(raw, action.showOnce ?? []);
      const result = rest as Record<string, unknown>;
      if (secrets.length)
        showOnceResult.value = {
          title: `${confirmHeader(action, [t])} succeeded`,
          secrets,
        };
      else if (action.preview || isOutcome(result))
        reportPreview(action, result);
      else
        toast.add({
          severity: "success",
          summary: successSummary(action, [t], { input: form }),
          life: 4000,
        });
      opts.onDone?.(action, result);
    } catch (e) {
      const prompt = heldPrompt(e);
      if (prompt && !confirmed)
        askAgain(action, new Map([[first.value, prompt]]));
      else fail(action, e);
    } finally {
      finish();
    }
  }

  function run(action: Action, on: ActionTarget[]): void {
    forgetBulkResult();
    held.value = null;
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
    // A route that is always critical is held by the gateway, which then says
    // what will run and what to type: that is the one confirmation asked.
    if (action.critical && !action.input && !action.preview && !action.open) {
      void execute(action);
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
    held.value = null;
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
