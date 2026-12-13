import { computed, ref, type Ref } from "vue";
import { useUserStorage } from "@/composables/useUserStorage";

const RECENT_LIMIT = 8;

function asFolderMap(value: unknown): Record<string, string[]> | undefined {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, string[]>)
    : undefined;
}

// Browser-style back/forward over visited folders, plus recent and bookmarked
// folders remembered per connection for the signed-in user.
export function useFolderHistory(storageKey: () => string, cwd: Ref<string>) {
  const back = ref<string[]>([]);
  const forward = ref<string[]>([]);
  const recent = useUserStorage<Record<string, string[]>>(
    "files.recent",
    {},
    {
      key: "shellcn.files.recent",
      read: asFolderMap,
    },
  );
  const bookmarks = useUserStorage<Record<string, string[]>>(
    "files.bookmarks",
    {},
    { key: "shellcn.files.bookmarks", read: asFolderMap },
  );

  const recentFolders = computed(() =>
    (recent.value[storageKey()] ?? []).filter((p) => p !== cwd.value),
  );
  const bookmarkedFolders = computed(() => bookmarks.value[storageKey()] ?? []);
  const bookmarked = computed(() =>
    bookmarkedFolders.value.includes(cwd.value),
  );

  // Records a folder the user reached by navigating (not by back/forward).
  function visit(from: string, to: string): void {
    if (from === to) return;
    back.value = [...back.value, from];
    forward.value = [];
  }

  function remember(path: string): void {
    const key = storageKey();
    const list = recent.value[key] ?? [];
    recent.value = {
      ...recent.value,
      [key]: [path, ...list.filter((p) => p !== path)].slice(0, RECENT_LIMIT),
    };
  }

  function takeBack(): string | undefined {
    const target = back.value.at(-1);
    if (target === undefined) return undefined;
    back.value = back.value.slice(0, -1);
    forward.value = [cwd.value, ...forward.value];
    return target;
  }

  function takeForward(): string | undefined {
    const [target, ...rest] = forward.value;
    if (target === undefined) return undefined;
    forward.value = rest;
    back.value = [...back.value, cwd.value];
    return target;
  }

  function toggleBookmark(path = cwd.value): void {
    const key = storageKey();
    const list = bookmarks.value[key] ?? [];
    bookmarks.value = {
      ...bookmarks.value,
      [key]: list.includes(path)
        ? list.filter((p) => p !== path)
        : [...list, path],
    };
  }

  function reset(): void {
    back.value = [];
    forward.value = [];
  }

  return {
    canGoBack: computed(() => back.value.length > 0),
    canGoForward: computed(() => forward.value.length > 0),
    recentFolders,
    bookmarkedFolders,
    bookmarked,
    visit,
    remember,
    takeBack,
    takeForward,
    toggleBookmark,
    reset,
  };
}
