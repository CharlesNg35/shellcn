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
