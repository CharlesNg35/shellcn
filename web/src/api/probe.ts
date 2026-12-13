import { api } from "./client";

export interface ProbeResult {
  value: unknown;
  summary?: string;
  details?: { label: string; value: string }[];
  match?: "new" | "same" | "changed";
  note?: string;
}

export interface ProbeRequest {
  field: string;
  config: Record<string, unknown>;
  transport?: string;
  connectionId?: string;
}

export function probeField(
  protocol: string,
  body: ProbeRequest,
): Promise<ProbeResult> {
  return api.post<ProbeResult>(
    `/plugins/${encodeURIComponent(protocol)}/config/probe`,
    body,
  );
}
