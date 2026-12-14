// A query editor's completion catalog, as its completion route answers it.
export type CompletionKind =
  | "keyword"
  | "namespace"
  | "table"
  | "view"
  | "column"
  | "function"
  | "method"
  | "command"
  | "snippet";

export interface CompletionSignature {
  params: string[];
  returns?: string;
}

export interface CompletionItem {
  label: string;
  type?: CompletionKind;
  detail?: string;
  info?: string;
  apply?: string;
  // The namespace of a table, "namespace.table" of a column.
  parent?: string;
  signatures?: CompletionSignature[];
}

export interface CompletionCatalog {
  items: CompletionItem[];
  defaultNamespace?: string;
  truncated?: boolean;
  // Tables listed without columns have them served one table at a time.
  columnsOnDemand?: boolean;
  // Set by the panel, never by the route: asks the route for one table's
  // columns, by their parent ("public.orders").
  loadColumns?: (relation: string) => Promise<CompletionCatalog>;
}

// The completion route param that asks for one table's columns.
export const COMPLETION_RELATION_PARAM = "relation";

export const EMPTY_CATALOG: CompletionCatalog = { items: [] };
