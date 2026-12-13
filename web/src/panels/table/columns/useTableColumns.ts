import { computed, ref, type Ref } from "vue";
import { fetchPage, type ResolveContext } from "@/api/dataSource";
import type {
  Column as ColumnSpec,
  ResourceIdentity,
  Row,
  TablePanelConfig,
} from "@/types/projection";
import { ColumnType } from "@/types/projection";
import { defaultColumnEditor, defaultColumnType } from "../cellEditing";
import { inferColumnType } from "../cells/cellFormat";

// Envelope keys the panel owns; never renderable as data.
export const INTERNAL = new Set(["_key", "_links", "__rid"]);
// Tree vocabulary, hidden only from rows shaped like tree nodes.
const TREE_KEYS = new Set(["key", "label", "leaf", "childrenSource", "badge"]);
const COLUMN_TYPES = new Set<string>(Object.values(ColumnType));

function isIdentity(v: unknown): v is ResourceIdentity {
  return Boolean(
    v && typeof v === "object" && "uid" in v && "kind" in (v as object),
  );
}

// envelopeKey reports keys a row carries for the panel rather than as data:
// the row's resource ref, and tree-node vocabulary on tree-shaped rows.
export function envelopeKey(row: Row, key: string): boolean {
  if (INTERNAL.has(key)) return true;
  if (key === "ref") return isIdentity(row.ref);
  return TREE_KEYS.has(key) && ("leaf" in row || "childrenSource" in row);
}

function dynamicColumn(row: Row, hidden: Set<string>): ColumnSpec | null {
  const r = row as Record<string, unknown>;
  const key = String(r.name ?? r.column_name ?? r.column ?? r.key ?? "");
  if (!key || hidden.has(key) || INTERNAL.has(key)) return null;
  const rawType = r.columnType ?? r.type;
  const type =
    typeof r.columnType === "string" && COLUMN_TYPES.has(r.columnType)
      ? (r.columnType as ColumnSpec["type"])
      : defaultColumnType(rawType);
  const editor =
    typeof r.editor === "string" && r.editor
      ? (r.editor as ColumnSpec["editor"])
      : defaultColumnEditor(rawType);
  return {
    key,
    label: String(r.label ?? r.name ?? r.column_name ?? r.column ?? key),
    type,
    editable: r.editable === true,
    editor: r.editable === true ? editor : undefined,
    readOnly: r.readOnly === true,
    nullable: r.nullable === true,
    sortable: r.sortable === true,
    filterable: r.filterable === true,
    redacted: r.redacted === true || undefined,
    dataType:
      typeof r.dataType === "string" && r.dataType ? r.dataType : undefined,
  };
}

export interface TableColumnsOptions {
  connectionId: () => string;
  config: () => TablePanelConfig | undefined;
  rows: Ref<Row[]>;
  context: () => ResolveContext;
}

// useTableColumns resolves a grid's columns: declared in the manifest, else
// fetched once from columnsSource, else inferred from the union of the page's
// keys (first-seen order) and typed from their values.
export function useTableColumns(opts: TableColumnsOptions) {
  const dynamicColumns = ref<ColumnSpec[]>([]);
  const loading = ref(false);
  const loaded = ref(false);

  const hidden = computed(() => new Set(opts.config()?.hiddenColumns ?? []));

  const inferred = computed<ColumnSpec[]>(() => {
    const seen = new Set<string>();
    const keys: string[] = [];
    for (const row of opts.rows.value.slice(0, 200)) {
      for (const key of Object.keys(row)) {
        if (seen.has(key)) continue;
        seen.add(key);
        if (!envelopeKey(row, key) && !hidden.value.has(key)) keys.push(key);
      }
    }
    return keys.map((key) => ({
      key,
      label: key,
      type: inferColumnType(opts.rows.value, key),
    }));
  });

  const columns = computed<ColumnSpec[]>(() => {
    const declared = opts.config()?.columns;
    if (declared?.length)
      return declared.filter((c) => !hidden.value.has(c.key));
    if (dynamicColumns.value.length) return dynamicColumns.value;
    return inferred.value;
  });

  // Key and link metadata a page carries in its envelope (SQL rows carry
  // _key and _links), merged with what the manifest declares.
  const primaryKeys = computed(() => {
    const keys = new Set<string>();
    for (const c of columns.value) if (c.primaryKey) keys.add(c.key);
    const sample = opts.rows.value[0]?._key;
    if (sample && typeof sample === "object")
      for (const k of Object.keys(sample)) keys.add(k);
    return keys;
  });
  const foreignKeys = computed(() => {
    const out = new Map<string, string>();
    for (const c of columns.value)
      if (c.foreignKey) out.set(c.key, c.foreignKey);
    const links = opts.rows.value[0]?._links;
    if (links)
      for (const [k, ref] of Object.entries(links))
        out.set(k, [ref.namespace, ref.name].filter(Boolean).join("."));
    return out;
  });

  async function load(): Promise<void> {
    const cfg = opts.config();
    if (cfg?.columns?.length || !cfg?.columnsSource) return;
    if (loading.value || loaded.value) return;
    loading.value = true;
    try {
      const page = await fetchPage<Row>(
        opts.connectionId(),
        cfg.columnsSource,
        opts.context(),
        { limit: 500 },
      );
      dynamicColumns.value = page.items
        .map((r) => dynamicColumn(r, hidden.value))
        .filter((col): col is ColumnSpec => Boolean(col));
      loaded.value = true;
    } finally {
      loading.value = false;
    }
  }

  function reset(): void {
    dynamicColumns.value = [];
    loaded.value = false;
  }

  function invalidate(): void {
    loaded.value = false;
  }

  return {
    columns,
    loading,
    primaryKeys,
    foreignKeys,
    load,
    reset,
    invalidate,
  };
}
