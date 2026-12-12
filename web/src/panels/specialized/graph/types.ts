export interface GraphField {
  name: string;
  type?: string;
  key?: string;
}

export interface GraphNode {
  id: string;
  label?: string;
  group?: string;
  fields?: GraphField[];
  summary?: string;
  properties?: Record<string, unknown>;
}

export interface GraphEdge {
  id?: string;
  source: string;
  target: string;
  label?: string;
  animated?: boolean;
  sourceField?: string;
  targetField?: string;
}

export interface GraphPayload {
  nodes?: GraphNode[];
  edges?: GraphEdge[];
}

export type GraphLayoutMode = "grid" | "lr" | "tb" | "manual";

export type GraphView = "diagram" | "list";

export interface Point {
  x: number;
  y: number;
}

export interface Size {
  width: number;
  height: number;
}
