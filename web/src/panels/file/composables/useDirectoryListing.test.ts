import { describe, expect, it, vi } from "vitest";
import type { FileEntry } from "@/types/projection";
import { useDirectoryListing, type FileListPage } from "./useDirectoryListing";

function entry(name: string): FileEntry {
  return { name, path: `/d/${name}`, isDir: false } as FileEntry;
}

function folder(names: string[], pageSize: number) {
  return vi.fn(
    async (_path: string, cursor?: string): Promise<FileListPage> => {
      const from = cursor ? Number(cursor) : 0;
      const to = from + pageSize;
      return {
        items: names.slice(from, to).map(entry),
        nextCursor: to < names.length ? String(to) : undefined,
        path: "/d",
      } as FileListPage;
    },
  );
}

const names = (n: number, prefix = "f") =>
  Array.from({ length: n }, (_, i) => `${prefix}${String(i).padStart(3, "0")}`);

describe("useDirectoryListing", () => {
  it("a refresh that keeps state reloads every page the user had loaded", async () => {
    const all = names(7);
    const fetchPage = folder(all, 3);
    const listing = useDirectoryListing({ initialPath: "/d", fetchPage });
    await listing.load("/d");
    await listing.loadMore();
    expect(listing.entries.value).toHaveLength(6);

    all.splice(1, 0, "a-new");
    await listing.load("/d", true);

    expect(listing.entries.value.map((e) => e.name)).toEqual(all.slice(0, 6));
    expect(listing.hasMore.value).toBe(true);
    expect(listing.loading.value).toBe(false);
  });

  it("a refresh that keeps state stops at the last page", async () => {
    const all = names(5);
    const fetchPage = folder(all, 3);
    const listing = useDirectoryListing({ initialPath: "/d", fetchPage });
    await listing.load("/d");
    await listing.loadMore();
    all.splice(3);

    await listing.load("/d", true);

    expect(listing.entries.value).toHaveLength(3);
    expect(listing.hasMore.value).toBe(false);
  });

  it("a plain load takes only the first page", async () => {
    const fetchPage = folder(names(7), 3);
    const listing = useDirectoryListing({ initialPath: "/d", fetchPage });
    await listing.load("/d");
    await listing.loadMore();

    await listing.load("/d");

    expect(listing.entries.value).toHaveLength(3);
  });

  it("a later page that fails keeps what was refetched and lets Load more go on", async () => {
    const fetchPage = folder(names(7), 3);
    const onError = vi.fn();
    const listing = useDirectoryListing({
      initialPath: "/d",
      fetchPage,
      onError,
    });
    await listing.load("/d");
    await listing.loadMore();
    fetchPage.mockImplementationOnce(fetchPage.getMockImplementation()!);
    fetchPage.mockRejectedValueOnce(new Error("gone"));

    await listing.load("/d", true);

    expect(onError).toHaveBeenCalledOnce();
    expect(listing.entries.value).toHaveLength(3);
    expect(listing.canLoadMore.value).toBe(true);
    expect(listing.error.value).toBeNull();
  });

  it("Load more waits while a refresh refetches pages", async () => {
    const fetchPage = folder(names(7), 3);
    const listing = useDirectoryListing({ initialPath: "/d", fetchPage });
    await listing.load("/d");
    await listing.loadMore();
    fetchPage.mockClear();

    const refresh = listing.load("/d", true);
    await listing.loadMore();
    await refresh;

    expect(fetchPage.mock.calls.map((c) => c[1])).toEqual([undefined, "3"]);
    expect(listing.entries.value).toHaveLength(6);
  });
});
