import type { Icon } from "@/types/projection";

export const PaletteGroup = {
  Recent: "Recent",
  Connections: "Connections",
  Navigate: "Go to",
  Resources: "Resources",
  Actions: "Actions",
  Commands: "Commands",
} as const;
export type PaletteGroup = (typeof PaletteGroup)[keyof typeof PaletteGroup];

export interface PaletteItem {
  id: string;
  group: PaletteGroup;
  label: string;
  detail?: string;
  icon?: Icon;
  keywords?: string;
  shortcut?: string;
  boost?: number;
  run: () => void | Promise<void>;
}

export interface PaletteSection {
  group: PaletteGroup;
  items: PaletteItem[];
}

const GROUP_ORDER: PaletteGroup[] = [
  PaletteGroup.Recent,
  PaletteGroup.Navigate,
  PaletteGroup.Connections,
  PaletteGroup.Resources,
  PaletteGroup.Actions,
  PaletteGroup.Commands,
];

function terms(query: string): string[] {
  return query.trim().toLowerCase().split(/\s+/).filter(Boolean);
}

// Scores how well an item matches every term; 0 means no match. The label
// weighs more than the detail and keywords, a prefix more than a word start,
// a word start more than an infix.
export function scoreItem(item: PaletteItem, query: string): number {
  const words = terms(query);
  const base = 1 + (item.boost ?? 0);
  if (!words.length) return base;
  const label = item.label.toLowerCase();
  const rest = `${item.detail ?? ""} ${item.keywords ?? ""}`.toLowerCase();
  let score = 0;
  for (const word of words) {
    const at = label.indexOf(word);
    if (at === 0) score += 8;
    else if (at > 0 && /[\s\-_./:@]/.test(label[at - 1] ?? "")) score += 5;
    else if (at > 0) score += 3;
    else if (rest.includes(word)) score += 1;
    else return 0;
  }
  if (label === words.join(" ")) score += 4;
  return score + base;
}

export function searchPalette(
  items: PaletteItem[],
  query: string,
  perGroup = 8,
): PaletteSection[] {
  const scored = items
    .map((item) => ({ item, score: scoreItem(item, query) }))
    .filter((s) => s.score > 0);
  const byGroup = new Map<
    PaletteGroup,
    { item: PaletteItem; score: number }[]
  >();
  for (const s of scored) {
    const list = byGroup.get(s.item.group) ?? [];
    list.push(s);
    byGroup.set(s.item.group, list);
  }
  const ranked: (PaletteSection & { best: number })[] = [];
  for (const group of GROUP_ORDER) {
    const list = byGroup.get(group);
    if (!list?.length) continue;
    list.sort(
      (a, b) => b.score - a.score || a.item.label.localeCompare(b.item.label),
    );
    ranked.push({
      group,
      best: list[0]!.score,
      items: list.slice(0, perGroup).map((s) => s.item),
    });
  }
  // With a query the best hit leads, so Enter runs what the user meant; the
  // group order only breaks ties.
  if (terms(query).length) ranked.sort((a, b) => b.best - a.best);
  return ranked.map(({ group, items }) => ({ group, items }));
}
