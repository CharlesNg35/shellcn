import type { PluginSummary } from "@/types/projection";

export function pluginSummary(
  name: string,
  category: string,
  order: number,
): PluginSummary {
  return {
    name,
    title: name.toUpperCase(),
    icon: { type: "lucide", value: "server" },
    category: {
      key: category,
      label: category,
      order,
      icon: { type: "lucide", value: "box" },
    },
  };
}
