import { ConnectionEnvironment } from "@/types/projection";

export interface EnvironmentMeta {
  value: ConnectionEnvironment;
  label: string;
  short: string;
  severity: "success" | "info" | "warn" | "danger";
  accent: string;
}

export const ENVIRONMENTS: EnvironmentMeta[] = [
  {
    value: ConnectionEnvironment.Dev,
    label: "Development",
    short: "DEV",
    severity: "success",
    accent: "bg-emerald-500",
  },
  {
    value: ConnectionEnvironment.Test,
    label: "Test",
    short: "TEST",
    severity: "info",
    accent: "bg-sky-500",
  },
  {
    value: ConnectionEnvironment.Staging,
    label: "Staging",
    short: "STG",
    severity: "warn",
    accent: "bg-amber-500",
  },
  {
    value: ConnectionEnvironment.Prod,
    label: "Production",
    short: "PROD",
    severity: "danger",
    accent: "bg-rose-500",
  },
];

export function environmentMeta(
  value: string | undefined,
): EnvironmentMeta | undefined {
  return value ? ENVIRONMENTS.find((e) => e.value === value) : undefined;
}

export function isProduction(value: string | undefined): boolean {
  return value === ConnectionEnvironment.Prod;
}
