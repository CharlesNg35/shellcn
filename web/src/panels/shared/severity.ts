import { Severity, type Severity as SeverityValue } from "@/types/projection";
import { badgeSeverityClass } from "@/primevue/preset";

// Resolves a status value to its severity; unmapped values (or no map) fall
// back to the neutral "secondary" style.
export function severityFor(
  severities: Record<string, SeverityValue> | undefined,
  value: unknown,
): SeverityValue {
  return severities?.[String(value ?? "").toLowerCase()] ?? Severity.Secondary;
}

export function badgeClassFor(
  severities: Record<string, SeverityValue> | undefined,
  value: unknown,
): string {
  return badgeSeverityClass[severityFor(severities, value)];
}

export function isEmptyValue(value: unknown): boolean {
  return value === undefined || value === null || value === "";
}
