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

const IDENT = String.raw`(?:"[^"]+"|\x60[^\x60]+\x60|[\w$]+)`;
const TABLE_REF = new RegExp(
  String.raw`\b(?:from|join|update|into)\s+(${IDENT}(?:\.${IDENT})?)((?:\s*(?:as\s+)?[\w$]+)?(?:\s*,\s*${IDENT}(?:\.${IDENT})?(?:\s+(?:as\s+)?[\w$]+)?)*)`,
  "gi",
);
const MORE_REFS = new RegExp(String.raw`,\s*(${IDENT}(?:\.${IDENT})?)`, "g");
const STATEMENT_SCAN = 20_000;

function unquote(name: string): string {
  return /^["\x60].*["\x60]$/.test(name) ? name.slice(1, -1) : name;
}

// statementTables lists the tables a statement reads or writes (FROM, JOIN,
// UPDATE, INTO and comma lists), as written: "name" or "ns.name".
export function statementTables(statement: string): string[] {
  const out = new Set<string>();
  for (const m of statement.matchAll(TABLE_REF)) {
    out.add(m[1].split(".").map(unquote).join("."));
    for (const more of (m[2] ?? "").matchAll(MORE_REFS)) {
      out.add(more[1].split(".").map(unquote).join("."));
    }
  }
  return [...out];
}

function statementAround(ctx: CompletionContext): string {
  const doc = ctx.state.doc;
  const from = Math.max(0, ctx.pos - STATEMENT_SCAN);
  const to = Math.min(doc.length, ctx.pos + STATEMENT_SCAN);
  const before = doc.sliceString(from, ctx.pos);
  const after = doc.sliceString(ctx.pos, to);
  const start = before.lastIndexOf(";") + 1;
  const end = after.indexOf(";");
  return before.slice(start) + (end < 0 ? after : after.slice(0, end));
}

// statementColumnSource offers the columns of the statement's tables for a
// bare word, e.g. `SELECT ema| FROM customers`, ranked above everything else.
function statementColumnSource(
  catalog: CompletionCatalog,
): CompletionSource | null {
  const byTable = new Map<string, Completion[]>();
  const byName = new Map<string, string[]>();
  for (const item of catalog.items) {
    if (item.type !== "column" || !item.parent) continue;
    let list = byTable.get(item.parent);
    if (!list) {
      byTable.set(item.parent, (list = []));
      const name = item.parent.slice(item.parent.indexOf(".") + 1);
      byName.set(name, [...(byName.get(name) ?? []), item.parent]);
    }
    list.push({ ...toCompletion(item), boost: 4 });
  }
  if (!byTable.size) return null;
  const resolve = (ref: string): string[] => {
    if (byTable.has(ref)) return [ref];
    const own = `${catalog.defaultNamespace ?? ""}.${ref}`;
    if (byTable.has(own)) return [own];
    return byName.get(ref) ?? [];
  };
  return (ctx: CompletionContext): CompletionResult | null => {
    const word = ctx.matchBefore(/[A-Za-z_][\w$]*/);
    if (!word && !ctx.explicit) return null;
    const from = word?.from ?? ctx.pos;
    if (from > 0 && ctx.state.doc.sliceString(from - 1, from) === ".") {
      return null;
    }
    const options: Completion[] = [];
    for (const ref of statementTables(statementAround(ctx))) {
      for (const key of resolve(ref)) options.push(...byTable.get(key)!);
    }
    if (!options.length) return null;
    return { from, options, validFor: /^[\w$]*$/ };
  };
}

const ALIAS_REF = new RegExp(
  String.raw`\b(?:from|join|update)\s+(${IDENT}(?:\.${IDENT})?)\s+(?:as\s+)?([A-Za-z_][\w$]*)`,
  "gi",
);
const NOT_ALIAS =
  /^(where|on|using|join|left|right|inner|outer|full|cross|natural|set|group|order|limit|union|having|window|lateral)$/i;

function statementAliases(statement: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const m of statement.matchAll(ALIAS_REF)) {
    if (NOT_ALIAS.test(m[2])) continue;
    out.set(m[2].toLowerCase(), m[1].split(".").map(unquote).join("."));
  }
  return out;
}

const DOTTED_REF = new RegExp(String.raw`(${IDENT}(?:\.${IDENT})?)\.[\w$]*`);

// onDemandColumnSource completes the columns of tables a capped catalog left
// out, asking for each table's columns the first time a completion needs
// them: after `table.` or an alias, and for a bare word in a statement that
// reads the table.
// A table whose columns failed to load is not asked for again on every
// keystroke; a denied or timing-out table would otherwise send a request each.
export const ON_DEMAND_RETRY_MS = 30_000;

export function onDemandColumnSource(
  catalog: CompletionCatalog,
  load: (relation: string) => Promise<CompletionCatalog>,
): CompletionSource | null {
  const withColumns = new Set<string>();
  for (const item of catalog.items) {
    if (item.type === "column" && item.parent) withColumns.add(item.parent);
  }
  const left = new Set<string>();
  const byName = new Map<string, string[]>();
  for (const item of catalog.items) {
    if ((item.type !== "table" && item.type !== "view") || !item.parent) {
      continue;
    }
    const key = `${item.parent}.${item.label}`;
    if (withColumns.has(key)) continue;
    left.add(key);
    byName.set(item.label, [...(byName.get(item.label) ?? []), key]);
  }
  if (!left.size) return null;
  const folded = new Map<string, string[]>();
  for (const key of left) {
    const lower = key.toLowerCase();
    folded.set(lower, [...(folded.get(lower) ?? []), key]);
  }
  const exact = (ref: string): string[] => {
    if (left.has(ref)) return [ref];
    const own = `${catalog.defaultNamespace ?? ""}.${ref}`;
    if (left.has(own)) return [own];
    return ref.includes(".") ? [] : (byName.get(ref) ?? []);
  };
  // An unquoted name folds case on the server (to lower case on PostgreSQL,
  // by lower_case_table_names on MySQL), so a ref that names no table as
  // typed matches one that differs only in case.
  const resolve = (ref: string): string[] => {
    const hit = exact(ref);
    if (hit.length) return hit;
    const lower = ref.toLowerCase();
    const own = `${catalog.defaultNamespace ?? ""}.${ref}`.toLowerCase();
    const named = ref.includes(".")
      ? []
      : [...left].filter(
          (k) => k.slice(k.lastIndexOf(".") + 1).toLowerCase() === lower,
        );
    const found = folded.get(lower) ?? folded.get(own) ?? named;
    const asFolded = found.filter((k) => k === k.toLowerCase());
    return asFolded.length ? asFolded : found;
  };
  const loaded = new Map<string, Promise<Completion[]>>();
  const failedAt = new Map<string, number>();
  const columnsOf = (key: string, boost?: number): Promise<Completion[]> => {
    let hit = loaded.get(key);
    if (!hit) {
      const failed = failedAt.get(key);
      if (failed !== undefined && Date.now() - failed < ON_DEMAND_RETRY_MS) {
        return Promise.resolve([]);
      }
      hit = load(key).then(
        (answer) => {
          failedAt.delete(key);
          return answer.items
            .filter((i) => i.type === "column" && i.parent === key)
            .map(toCompletion);
        },
        () => {
          loaded.delete(key);
          failedAt.set(key, Date.now());
          return [];
        },
      );
      loaded.set(key, hit);
    }
    return hit.then((list) =>
      boost === undefined ? list : list.map((c) => ({ ...c, boost })),
    );
  };
  const gather = async (keys: string[], boost?: number) =>
    (await Promise.all(keys.map((k) => columnsOf(k, boost)))).flat();

  return async (ctx: CompletionContext): Promise<CompletionResult | null> => {
    const dotted = ctx.matchBefore(DOTTED_REF);
    if (dotted) {
      const ref = dotted.text.slice(0, dotted.text.lastIndexOf("."));
      const name = ref.split(".").map(unquote).join(".");
      const alias = statementAliases(statementAround(ctx)).get(
        name.toLowerCase(),
      );
      const keys = resolve(alias ?? name);
      if (!keys.length) return null;
      const options = await gather(keys);
      if (!options.length) return null;
      return {
        from: dotted.from + dotted.text.lastIndexOf(".") + 1,
        options,
        validFor: /^[\w$]*$/,
      };
    }
    const word = ctx.matchBefore(/[A-Za-z_][\w$]*/);
    if (!word && !ctx.explicit) return null;
    const keys = statementTables(statementAround(ctx)).flatMap(resolve);
    if (!keys.length) return null;
    const options = await gather(keys, 4);
    if (!options.length) return null;
    return { from: word?.from ?? ctx.pos, options, validFor: /^[\w$]*$/ };
  };
}

export interface CompletionSetup {
  catalog: CompletionCatalog;
  dialect?: SQLDialect;
  sql: boolean;
  loadColumns?: (relation: string) => Promise<CompletionCatalog>;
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
    const columns = statementColumnSource(catalog);
    if (columns) sources.push(columns);
    const onDemand =
      catalog.columnsOnDemand && setup.loadColumns
        ? onDemandColumnSource(catalog, setup.loadColumns)
        : null;
    if (onDemand) sources.push(onDemand);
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
