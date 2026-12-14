import type { DashboardCell } from "@/types/projection";

export const MAX_SPAN = 2;
// Heights are whole rows of ROW_REM; no rows means the cell's natural height.
export const ROW_REM = 4;
export const MIN_ROWS = 3;
export const MAX_ROWS = 15;

export type MoveTarget = "first" | "earlier" | "later" | "last";

export interface LayoutItem {
  key: string;
  span: number;
  rows?: number;
}

export interface StoredLayout {
  v: 1;
  items: LayoutItem[];
}

function clampSpan(span: unknown): number {
  const n = Math.round(Number(span));
  return Number.isFinite(n) ? Math.min(MAX_SPAN, Math.max(1, n)) : 1;
}

function clampRows(rows: unknown): number | undefined {
  if (rows === undefined || rows === null) return undefined;
  const n = Math.round(Number(rows));
  if (!Number.isFinite(n)) return undefined;
  return Math.min(MAX_ROWS, Math.max(MIN_ROWS, n));
}

export function defaultLayout(cells: DashboardCell[]): LayoutItem[] {
  return cells.map((c) => ({ key: c.key, span: clampSpan(c.span ?? 1) }));
}

// A saved layout meets the manifest as it is now: cells it no longer has are
// dropped, cells it gained go at the end with their manifest width, and
// anything malformed falls back to the default.
export function reconcile(
  cells: DashboardCell[],
  saved: unknown,
): LayoutItem[] {
  const defaults = defaultLayout(cells);
  const stored = (saved as StoredLayout | null)?.items;
  if (!Array.isArray(stored)) return defaults;
  const known = new Map(defaults.map((d) => [d.key, d]));
  const out: LayoutItem[] = [];
  for (const item of stored) {
    const key = (item as LayoutItem | null)?.key;
    if (typeof key !== "string" || !known.has(key)) continue;
    known.delete(key);
    const rows = clampRows(item.rows);
    out.push(
      rows === undefined
        ? { key, span: clampSpan(item.span) }
        : { key, span: clampSpan(item.span), rows },
    );
  }
  return [...out, ...known.values()];
}

export function isDefault(
  cells: DashboardCell[],
  layout: LayoutItem[],
): boolean {
  const defaults = defaultLayout(cells);
  return (
    layout.length === defaults.length &&
    layout.every(
      (item, i) =>
        item.key === defaults[i].key &&
        item.span === defaults[i].span &&
        item.rows === undefined,
    )
  );
}

export function toStored(layout: LayoutItem[]): StoredLayout {
  return { v: 1, items: layout.map((item) => ({ ...item })) };
}

// Moves key to index `to` (clamped) in an ordered key list.
export function moveKey(keys: string[], key: string, to: number): string[] {
  const from = keys.indexOf(key);
  if (from < 0) return keys;
  const target = Math.min(keys.length - 1, Math.max(0, to));
  if (target === from) return keys;
  const next = [...keys];
  next.splice(from, 1);
  next.splice(target, 0, key);
  return next;
}

export function resizeItem(
  layout: LayoutItem[],
  key: string,
  size: { span?: number; rows?: number | null },
): LayoutItem[] {
  return layout.map((item) => {
    if (item.key !== key) return item;
    const span = size.span === undefined ? item.span : clampSpan(size.span);
    const rows =
      size.rows === undefined
        ? item.rows
        : size.rows === null
          ? undefined
          : clampRows(size.rows);
    return rows === undefined ? { key, span } : { key, span, rows };
  });
}

// Keys allow only these characters per part; anything else in a kind or cell
// key becomes "-".
function keyPart(text: string): string {
  return text.replace(/[^A-Za-z0-9_:-]/g, "-").slice(0, 48) || "-";
}

// Names a dashboard for its saved layout: the connection-level dashboard, or a
// dashboard panel by the resource kind it shows (every resource of a kind
// shares one arrangement) and its first cell, which tells two dashboards on
// the same kind apart and survives the plugin appending cells.
export function layoutKey(
  where: "connection" | { kind?: string; firstCell?: string },
): string {
  if (where === "connection") return "dashboard.connection";
  return `dashboard.${keyPart(where.kind ?? "tab")}.${keyPart(where.firstCell ?? "cells")}`;
}
