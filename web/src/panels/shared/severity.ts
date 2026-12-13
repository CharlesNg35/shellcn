import { Severity, type Severity as SeverityValue } from "@/types/projection";
import { badgeSeverityClass } from "@/primevue/preset";

type SeverityMap = Readonly<Record<string, SeverityValue>>;

function words(severity: SeverityValue, list: string): SeverityMap {
  return Object.fromEntries(list.split(" ").map((w) => [w, severity]));
}

// Lifecycle words every protocol shares, used only when a badge declares no
// map of its own; categorical values (roles, types) stay neutral.
const COMMON_STATES: SeverityMap = {
  ...words(
    Severity.Success,
    "running active ready healthy ok succeeded success completed complete bound available deployed online up passing passed connected synced",
  ),
  ...words(
    Severity.Warn,
    "pending warning warn degraded progressing waiting terminating suspended starting restarting updating draining",
  ),
  ...words(
    Severity.Danger,
    "failed failure error critical unhealthy down offline lost evicted dead rejected disconnected crashloopbackoff imagepullbackoff errimagepull oomkilled",
  ),
  ...words(Severity.Info, "info"),
};

// Resolves a status value to its severity: the declared map when there is one,
// otherwise the shared lifecycle vocabulary; anything else is neutral.
export function severityFor(
  severities: Record<string, SeverityValue> | undefined,
  value: unknown,
): SeverityValue {
  const key = String(value ?? "").toLowerCase();
  const map =
    severities && Object.keys(severities).length ? severities : COMMON_STATES;
  return map[key] ?? Severity.Secondary;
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
