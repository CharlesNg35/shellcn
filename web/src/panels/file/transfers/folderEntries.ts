// A folder dropped or picked for upload becomes its folders (created first,
// empty ones included) and its files with the folder each lands in.
export interface PickedFolderTree {
  dirs: string[];
  files: PickedFile[];
}

export interface PickedFile {
  file: File;
  // The folder inside the upload, "" for the top level ("photos/2024").
  relativeDir: string;
}

// Past this many entries a drop is refused rather than walked further.
export const MAX_FOLDER_ENTRIES = 10000;

export class FolderTooLargeError extends Error {
  constructor() {
    super(
      `This folder holds more than ${MAX_FOLDER_ENTRIES.toLocaleString()} items. Upload it in parts or as an archive.`,
    );
    this.name = "FolderTooLargeError";
  }
}

// dropEntries must run inside the drop handler: a DataTransfer is emptied once
// the event returns.
export function dropEntries(event: DragEvent): FileSystemEntry[] {
  const items = event.dataTransfer?.items;
  if (!items) return [];
  const out: FileSystemEntry[] = [];
  for (const item of Array.from(items)) {
    if (item.kind !== "file") continue;
    const entry = item.webkitGetAsEntry?.();
    if (entry) out.push(entry);
  }
  return out;
}

export function hasFolder(entries: FileSystemEntry[]): boolean {
  return entries.some((e) => e.isDirectory);
}

function fileOf(entry: FileSystemFileEntry): Promise<File> {
  return new Promise((resolve, reject) => entry.file(resolve, reject));
}

function readBatch(
  reader: FileSystemDirectoryReader,
): Promise<FileSystemEntry[]> {
  return new Promise((resolve, reject) => reader.readEntries(resolve, reject));
}

// Directory readers hand out entries in batches until an empty one.
async function children(
  dir: FileSystemDirectoryEntry,
): Promise<FileSystemEntry[]> {
  const reader = dir.createReader();
  const out: FileSystemEntry[] = [];
  for (;;) {
    const batch = await readBatch(reader);
    if (!batch.length) return out;
    out.push(...batch);
    if (out.length > MAX_FOLDER_ENTRIES) throw new FolderTooLargeError();
  }
}

export async function readDropped(
  entries: FileSystemEntry[],
): Promise<PickedFolderTree> {
  const tree: PickedFolderTree = { dirs: [], files: [] };
  const queue: Array<{ entry: FileSystemEntry; dir: string }> = entries.map(
    (entry) => ({ entry, dir: "" }),
  );
  let seen = 0;
  while (queue.length) {
    const { entry, dir } = queue.shift()!;
    if (++seen > MAX_FOLDER_ENTRIES) throw new FolderTooLargeError();
    if (entry.isFile) {
      tree.files.push({
        file: await fileOf(entry as FileSystemFileEntry),
        relativeDir: dir,
      });
      continue;
    }
    const path = dir ? `${dir}/${entry.name}` : entry.name;
    tree.dirs.push(path);
    for (const child of await children(entry as FileSystemDirectoryEntry))
      queue.push({ entry: child, dir: path });
  }
  return tree;
}

// A folder picker gives files with webkitRelativePath ("photos/2024/a.jpg");
// empty folders are not reported by browsers.
export function fromPicked(files: File[]): PickedFolderTree {
  const dirs = new Set<string>();
  const picked: PickedFile[] = [];
  for (const file of files) {
    const rel = file.webkitRelativePath || file.name;
    const parts = rel.split("/").filter(Boolean);
    parts.pop();
    for (let i = 1; i <= parts.length; i++)
      dirs.add(parts.slice(0, i).join("/"));
    picked.push({ file, relativeDir: parts.join("/") });
  }
  if (picked.length > MAX_FOLDER_ENTRIES) throw new FolderTooLargeError();
  return { dirs: [...dirs].sort(), files: picked };
}
