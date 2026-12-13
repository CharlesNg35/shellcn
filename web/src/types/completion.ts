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
}

export const EMPTY_CATALOG: CompletionCatalog = { items: [] };
