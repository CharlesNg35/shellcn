import { formatBytes, formatDurationSeconds, formatRate } from "@/lib/format";

export type UnitKind = "bytes" | "rate" | "percent" | "seconds" | "plain";

export function unitKind(unit: string | undefined): UnitKind {
  switch ((unit ?? "").trim()) {
    case "bytes":
    case "B":
      return "bytes";
    case "bytes/s":
    case "B/s":
      return "rate";
    case "%":
    case "percent":
      return "percent";
    case "seconds":
    case "s":
      return "seconds";
    default:
      return "plain";
  }
}

// Compact magnitude for chart axes and tiles: 2.5M, 12k.
export function formatCompact(value: number): string {
  if (!Number.isFinite(value)) return "—";
  const abs = Math.abs(value);
  if (abs >= 1e9) return `${trim(value / 1e9)}B`;
  if (abs >= 1e6) return `${trim(value / 1e6)}M`;
  if (abs >= 1e4) return `${trim(value / 1e3)}k`;
  if (Number.isInteger(value)) return String(value);
  if (abs < 1) return value.toFixed(3).replace(/0+$/, "").replace(/\.$/, "");
  return trim(value);
}

function trim(value: number): string {
  return value.toFixed(1).replace(/\.0$/, "");
}

// The value and the unit suffix to show next to it; byte and duration units
// fold their own magnitude into the value.
export function formatMetric(
  value: number | null | undefined,
  unit: string | undefined,
): { value: string; unit: string } {
  if (value === null || value === undefined || !Number.isFinite(value)) {
    return { value: "—", unit: "" };
  }
  switch (unitKind(unit)) {
    case "bytes":
      return { value: formatBytes(Math.max(0, value)), unit: "" };
    case "rate":
      return { value: formatRate(Math.max(0, value)), unit: "" };
    case "seconds":
      return { value: formatDurationSeconds(value), unit: "" };
    case "percent":
      return { value: trim(value), unit: "%" };
    default:
      return { value: formatCompact(value), unit: unit ?? "" };
  }
}

export function formatMetricText(
  value: number | null | undefined,
  unit: string | undefined,
): string {
  const out = formatMetric(value, unit);
  if (out.value === "—") return out.value;
  if (!out.unit) return out.value;
  return out.unit === "%" ? `${out.value}%` : `${out.value} ${out.unit}`;
}

export type ThresholdLevel = "ok" | "warn" | "critical";

// hasThreshold tells a set threshold from an absent one; 0 is a threshold.
export function hasThreshold(at: number | null | undefined): at is number {
  return typeof at === "number" && Number.isFinite(at);
}

// thresholdLevel grades a value against its thresholds; a missing threshold is
// unset, and 0 is one like any other. With lowerIsWorse, reaching a threshold
// means falling to or below it.
export function thresholdLevel(
  value: number | null | undefined,
  warnAt?: number,
  criticalAt?: number,
  lowerIsWorse = false,
): ThresholdLevel {
  if (value === null || value === undefined) return "ok";
  const reached = (at?: number) =>
    hasThreshold(at) && (lowerIsWorse ? value <= at : value >= at);
  if (reached(criticalAt)) return "critical";
  if (reached(warnAt)) return "warn";
  return "ok";
}

// thresholdLabel names a reached level in words, so it reads even where its
// colour cannot be seen (an empty bar, a value at 0).
export function thresholdLabel(
  level: ThresholdLevel,
  lowerIsWorse = false,
): string {
  if (level === "critical") return "Critical";
  if (level === "warn") return lowerIsWorse ? "Low" : "High";
  return "";
}

export const thresholdTextClass: Record<ThresholdLevel, string> = {
  ok: "",
  warn: "text-amber-700 dark:text-amber-400",
  critical: "text-red-600 dark:text-red-400",
};

export const thresholdColor: Record<ThresholdLevel, string | null> = {
  ok: null,
  warn: "#f59e0b",
  critical: "#ef4444",
};

// healthyColor marks a thresholded value that is within bounds, so a palette
// slot that happens to be amber never reads as a warning.
export const healthyColor = "#10b981";

// On a light surface the default shades fall under 3:1, so a gauge's arc
// takes the next darker one there.
export const lightThresholdColor: Record<ThresholdLevel, string | null> = {
  ok: null,
  warn: "#d97706",
  critical: "#dc2626",
};
export const lightHealthyColor = "#059669";

// Threshold label text is small, so it needs 4.5:1 rather than the 3:1 a
// line or arc needs; on a light surface that takes darker shades still.
export const thresholdLabelColor: Record<
  "light" | "dark",
  Record<ThresholdLevel, string | null>
> = {
  light: { ok: null, warn: "#b45309", critical: "#dc2626" },
  dark: thresholdColor,
};
