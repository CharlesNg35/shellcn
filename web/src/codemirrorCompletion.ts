import {
  autocompletion,
  type Completion,
  type CompletionContext,
  type CompletionResult,
  type CompletionSource,
} from "@codemirror/autocomplete";
import {
  keywordCompletionSource,
  schemaCompletionSource,
  type SQLDialect,
  type SQLNamespace,
} from "@codemirror/lang-sql";
import type { Extension } from "@codemirror/state";
import type {
  CompletionCatalog,
  CompletionItem,
  CompletionKind,
} from "@/types/completion";
import { signatureHelp, type SignatureIndex } from "./codemirrorSignature";

const ICON: Record<CompletionKind, string> = {
  keyword: "keyword",
  namespace: "namespace",
  table: "type",
  view: "type",
  column: "property",
  function: "function",
  method: "method",
  command: "keyword",
  snippet: "text",
};

// Columns and tables rank above functions, functions above keywords.
const BOOST: Partial<Record<CompletionKind, number>> = {
  column: 3,
  table: 2,
  view: 2,
  function: 1,
  method: 1,
};

function signatureLabel(item: CompletionItem): string | undefined {
  const sig = item.signatures?.[0];
  if (!sig) return item.detail;
  const params = `(${sig.params.join(", ")})`;
  return sig.returns ? `${params} → ${sig.returns}` : params;
}

export function toCompletion(item: CompletionItem): Completion {
  const kind = item.type ?? "keyword";
  return {
    label: item.label,
    type: ICON[kind] ?? kind,
    detail:
      kind === "function" || kind === "method"
        ? signatureLabel(item)
        : item.detail,
    info: item.info || undefined,
    apply: item.apply,
    boost: BOOST[kind],
  };
}

// buildSqlSchema turns the catalog into a lang-sql namespace tree, so tables
// complete after FROM/JOIN and typed columns after `table.` or an alias.
export function buildSqlSchema(catalog: CompletionCatalog): SQLNamespace {
  const namespaces = new Map<string, Completion>();
  const tables = new Map<
    string,
    Map<string, { self: Completion; columns: Completion[] }>
  >();
  const tableEntry = (ns: string, name: string, self?: Completion) => {
    let byName = tables.get(ns);
    if (!byName) tables.set(ns, (byName = new Map()));
    let entry = byName.get(name);
    if (!entry) {
      entry = { self: self ?? { label: name, type: "type" }, columns: [] };
      byName.set(name, entry);
    } else if (self) entry.self = self;
    return entry;
  };
  for (const item of catalog.items) {
    switch (item.type) {
      case "namespace":
        namespaces.set(item.label, toCompletion(item));
        break;
      case "table":
      case "view":
        if (item.parent)
          tableEntry(item.parent, item.label, toCompletion(item));
        break;
      case "column": {
        const dot = item.parent?.indexOf(".") ?? -1;
        if (!item.parent || dot < 0) break;
        tableEntry(
          item.parent.slice(0, dot),
          item.parent.slice(dot + 1),
        ).columns.push(toCompletion(item));
        break;
      }
    }
  }
  const out: Record<string, SQLNamespace> = {};
  for (const [ns, byName] of tables) {
    const children: Record<string, SQLNamespace> = {};
    for (const [name, entry] of byName) {
      children[name] = { self: entry.self, children: entry.columns };
    }
    out[ns] = {
      self: namespaces.get(ns) ?? { label: ns, type: "namespace" },
      children,
    };
  }
  return out;
}

export function signatureIndex(
  catalog: CompletionCatalog,
  caseSensitive: boolean,
): SignatureIndex {
  const index: SignatureIndex = new Map();
  for (const item of catalog.items) {
    if (!item.signatures?.length) continue;
    const name = item.label.split(".").pop() ?? item.label;
    index.set(caseSensitive ? name : name.toLowerCase(), {
      name,
      info: item.info,
      signatures: item.signatures,
    });
  }
  return index;
}

function wordSource(options: Completion[]): CompletionSource {
  return (ctx: CompletionContext): CompletionResult | null => {
    const word = ctx.matchBefore(/[$A-Za-z_][\w.$]*/);
    if (!word && !ctx.explicit) return null;
    return { from: word?.from ?? ctx.pos, options, validFor: /^[\w.$]*$/ };
  };
}

// memberSource completes methods after a dot, e.g. `db.orders.fi|`.
function memberSource(options: Completion[]): CompletionSource {
  return (ctx: CompletionContext): CompletionResult | null => {
    const member = ctx.matchBefore(/\.[\w$]*/);
    if (!member) return null;
    return { from: member.from + 1, options, validFor: /^[\w$]*$/ };
  };
}

export interface CompletionSetup {
  catalog: CompletionCatalog;
  dialect?: SQLDialect;
  sql: boolean;
}

export function completionExtension(setup: CompletionSetup): Extension {
  const { catalog, dialect, sql } = setup;
  if (!catalog.items.length && !dialect) return [];
  const sources: CompletionSource[] = [];
  if (sql) {
    const schema = buildSqlSchema(catalog);
    if (Object.keys(schema).length) {
      sources.push(
        schemaCompletionSource({
          schema,
          dialect,
          defaultSchema: catalog.defaultNamespace || undefined,
        }),
      );
    }
    const loose = catalog.items
      .filter(
        (i) =>
          i.type !== "table" &&
          i.type !== "view" &&
          i.type !== "column" &&
          i.type !== "namespace",
      )
      .map(toCompletion);
    if (loose.length) sources.push(wordSource(loose));
    if (dialect) sources.push(keywordCompletionSource(dialect, true));
  } else {
    const methods = catalog.items.filter((i) => i.type === "method");
    const others = catalog.items.filter((i) => i.type !== "method");
    if (others.length) sources.push(wordSource(others.map(toCompletion)));
    if (methods.length) sources.push(memberSource(methods.map(toCompletion)));
  }
  return [
    autocompletion({
      override: sources,
      activateOnTyping: true,
      activateOnTypingDelay: 100,
      maxRenderedOptions: 80,
      icons: true,
    }),
    signatureHelp(signatureIndex(catalog, !sql)),
  ];
}
