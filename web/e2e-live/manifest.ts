import type { APIRequestContext } from "@playwright/test";

interface ManifestOption {
  label: string;
  value: unknown;
}

interface ManifestField {
  key: string;
  label: string;
  type: string;
  options?: ManifestOption[];
  probe?: { label: string; confirmLabel?: string };
}

export interface PluginManifest {
  name: string;
  title: string;
  layout?: string;
  supportedTransports?: string[];
  tabs?: { key: string; label: string }[];
  config: { groups: { fields: ManifestField[] | null }[] | null };
}

const cache = new Map<string, Promise<PluginManifest>>();

export function pluginManifest(
  request: APIRequestContext,
  plugin: string,
): Promise<PluginManifest> {
  let manifest = cache.get(plugin);
  if (!manifest) {
    manifest = request.get(`/api/plugins/${plugin}`).then(async (res) => {
      if (!res.ok())
        throw new Error(`manifest ${plugin}: HTTP ${res.status()}`);
      return (await res.json()) as PluginManifest;
    });
    cache.set(plugin, manifest);
  }
  return manifest;
}

export function manifestField(
  manifest: PluginManifest,
  key: string,
): ManifestField {
  const field = (manifest.config.groups ?? [])
    .flatMap((group) => group.fields ?? [])
    .find((f) => f.key === key);
  if (!field) throw new Error(`${manifest.name}: no config field "${key}"`);
  return field;
}

export function optionLabel(
  manifest: PluginManifest,
  key: string,
  value: unknown,
): string {
  const option = manifestField(manifest, key).options?.find(
    (o) => o.value === value,
  );
  if (!option) {
    throw new Error(`${manifest.name}.${key}: no option with value ${value}`);
  }
  return option.label;
}

// probeValue fills a field through its trust-on-first-use probe: fetch, then
// confirm in the review dialog, exactly as a user pins a value.
export function probeValue(
  manifest: PluginManifest,
  key: string,
): { probe: { label: string; confirm: string } } {
  const probe = manifestField(manifest, key).probe;
  if (!probe) throw new Error(`${manifest.name}: field "${key}" has no probe`);
  return {
    probe: {
      label: probe.label,
      confirm: probe.confirmLabel ?? "Use this value",
    },
  };
}

// Fetches a trust-on-first-use value (an SSH host key) through the same probe
// the connection form runs, for a connection a spec creates through the API.
export async function probedConfigValue(
  request: APIRequestContext,
  csrfToken: string,
  protocol: string,
  field: string,
  config: Record<string, unknown>,
): Promise<unknown> {
  const res = await request.post(`/api/plugins/${protocol}/config/probe`, {
    headers: { "X-CSRF-Token": csrfToken },
    data: { field, transport: "direct", config },
  });
  if (res.status() !== 200) {
    throw new Error(
      `probe ${protocol}.${field}: ${res.status()} ${await res.text()}`,
    );
  }
  return ((await res.json()) as { value: unknown }).value;
}
