import { defineStore } from "pinia";
import { computed, reactive, ref } from "vue";
import { ApiError } from "@/api/client";
import {
  routeURL,
  runAction,
  UploadCancelledError,
  uploadFiles,
} from "@/api/dataSource";
import type { CrossTransferRequest } from "@/api/transfers";
import { registerConnectionCleanup } from "@/stores/connectionCleanup";
import { registerSessionCleanup } from "@/stores/session";
import { describeFileError } from "../composables/useFileFeedback";
import { formatBytes } from "../fileTypes";
import {
  BUFFERED_DOWNLOAD_LIMIT,
  downloadWithProgress,
  handOffDownload,
} from "./download";
import type { PickedFolderTree } from "./folderEntries";
import { CrossTransferFailed, runCrossTransfer } from "./crossTransfer";
import {
  isActive,
  TransferState,
  type Transfer,
  type TransferKind,
  type TransferTarget,
  type UploadTarget,
} from "./types";

// At most this many transfers move bytes at once, across all connections; the
// rest wait in line.
export const MAX_CONCURRENT_TRANSFERS = 3;

// A transfer's name with its last segment swapped, so a file inside an
// uploaded folder keeps its folder.
function renamed(display: string, name: string): string {
  const slash = display.lastIndexOf("/");
  return slash < 0 ? name : `${display.slice(0, slash + 1)}${name}`;
}

interface Job {
  run: (signal: AbortSignal, t: Transfer) => Promise<void>;
  controller?: AbortController;
  overwrite: boolean;
  // The server keeps the existing file and writes this one under the first
  // free "name (n).ext", reporting the name it used.
  keepBoth: boolean;
  // Called when an upload lands, so a browser showing its folder refreshes.
  changed: string[];
}

// What a batch came to once none of it is moving: what landed, what failed,
// what the user stopped, and what waits for consent to replace.
export interface BatchOutcome {
  connectionId: string;
  kind: TransferKind;
  done: number;
  failed: Transfer[];
  cancelled: number;
  conflicts: Transfer[];
  // The names of the transfers that finished, and where a cross-connection
  // batch landed.
  names: string[];
  targetConnectionId?: string;
  seq: number;
}

export interface FolderChange {
  connectionId: string;
  dir: string;
  seq: number;
}

let nextId = 0;
let nextBatch = 0;

function joinPath(dir: string, name: string): string {
  if (!name) return dir;
  return dir === "/" ? `/${name}` : `${dir.replace(/\/+$/, "")}/${name}`;
}

function parentOf(path: string): string {
  const trimmed = path.replace(/\/+$/, "");
  const idx = trimmed.lastIndexOf("/");
  return idx <= 0 ? "/" : trimmed.slice(0, idx);
}

function isCancel(e: unknown): boolean {
  return (
    e instanceof UploadCancelledError ||
    (e instanceof DOMException && e.name === "AbortError")
  );
}

// The file transfer queue outlives the panel that started it: switching tabs
// or closing the browser view keeps transfers going. Disconnecting a
// connection or signing out cancels its transfers.
export const useTransferStore = defineStore("fileTransfers", () => {
  const transfers = ref<Transfer[]>([]);
  const jobs = new Map<string, Job>();
  const lastChange = ref<FolderChange | null>(null);
  const settled = ref<BatchOutcome | null>(null);
  const reported = new Set<string>();
  let changeSeq = 0;

  const running = computed(
    () =>
      transfers.value.filter(
        (t) =>
          t.state === TransferState.Running ||
          t.state === TransferState.Processing,
      ).length,
  );

  function forConnection(connectionId: string): Transfer[] {
    return transfers.value.filter((t) => t.connectionId === connectionId);
  }

  function find(id: string): Transfer | undefined {
    return transfers.value.find((t) => t.id === id);
  }

  function add(entry: Omit<Transfer, "id" | "loaded">, job: Job): Transfer {
    const transfer = reactive<Transfer>({
      ...entry,
      id: `t${++nextId}`,
      loaded: 0,
    });
    transfers.value.push(transfer);
    jobs.set(transfer.id, job);
    return transfer;
  }

  function finish(t: Transfer, state: TransferState, error?: string): void {
    t.state = state;
    t.error = error;
    t.finishedAt = Date.now();
  }

  function settle(batch: number): void {
    const members = transfers.value.filter((t) => t.batch === batch);
    if (!members.length || members.some(isActive)) return;
    const fresh = members.filter((t) => !reported.has(t.id));
    if (!fresh.length) return;
    for (const t of fresh) reported.add(t.id);
    settled.value = {
      connectionId: fresh[0]!.connectionId,
      kind: fresh[0]!.kind,
      done: fresh.filter((t) => t.state === TransferState.Done).length,
      failed: fresh.filter((t) => t.state === TransferState.Failed),
      cancelled: fresh.filter((t) => t.state === TransferState.Cancelled)
        .length,
      conflicts: fresh.filter((t) => t.state === TransferState.Conflict),
      names: fresh
        .filter((t) => t.state === TransferState.Done)
        .map((t) => t.name),
      targetConnectionId: fresh[0]!.targetConnectionId,
      seq: ++changeSeq,
    };
  }

  function announce(connectionId: string, dirs: string[]): void {
    for (const dir of new Set(dirs))
      lastChange.value = { connectionId, dir, seq: ++changeSeq };
  }

  async function start(t: Transfer): Promise<void> {
    const job = jobs.get(t.id);
    if (!job) return;
    const controller = new AbortController();
    job.controller = controller;
    t.state = TransferState.Running;
    t.loaded = 0;
    t.error = undefined;
    t.startedAt = Date.now();
    try {
      await job.run(controller.signal, t);
      if (controller.signal.aborted) {
        finish(t, TransferState.Cancelled);
        return;
      }
      t.loaded = t.size;
      finish(t, TransferState.Done);
      if (t.kind === "upload") announce(t.connectionId, job.changed);
    } catch (e) {
      if (controller.signal.aborted || isCancel(e)) {
        finish(t, TransferState.Cancelled);
      } else if (
        e instanceof ApiError &&
        e.status === 409 &&
        t.kind !== "download" &&
        !job.overwrite &&
        !job.keepBoth
      ) {
        finish(t, TransferState.Conflict, describeFileError(e));
      } else {
        finish(t, TransferState.Failed, describeFileError(e));
        if (e instanceof CrossTransferFailed && e.final) t.fatal = true;
      }
    } finally {
      job.controller = undefined;
      pump();
      settle(t.batch);
    }
  }

  function pump(): void {
    let free = MAX_CONCURRENT_TRANSFERS - running.value;
    for (const t of transfers.value) {
      if (free <= 0) return;
      if (t.state !== TransferState.Queued) continue;
      free -= 1;
      void start(t);
    }
  }

  // Connections whose server turned out not to create exclusively: their
  // keep both is a checked create, and the conflict prompt says so.
  const checkedOnly = new Set<string>();

  function keepBothChecked(connectionId: string): void {
    checkedOnly.add(connectionId);
    for (const t of forConnection(connectionId))
      if (t.keepBoth === "exclusive") t.keepBoth = "checked";
  }

  function uploadJob(
    target: UploadTarget,
    file: File,
    dir: string,
    ensureDir: (dir: string) => Promise<void>,
    changed: string[],
  ): Job {
    const job: Job = {
      overwrite: false,
      keepBoth: false,
      changed,
      run: async (signal, t) => {
        await ensureDir(dir);
        const params: Record<string, string> = {
          ...target.baseParams,
          [target.pathParam]: dir,
        };
        if (job.overwrite) params.overwrite = "1";
        else if (job.keepBoth) params.keep_both = "1";
        const result = await uploadFiles(
          target.connectionId,
          target.routeId,
          target.ctx,
          [file],
          params,
          target.fieldName,
          {
            signal,
            onProgress: (p) => {
              t.loaded = p.loaded;
              if (p.processing && t.state === TransferState.Running)
                t.state = TransferState.Processing;
            },
          },
        );
        if ((result as { keepBoth?: unknown }).keepBoth === "checked")
          keepBothChecked(target.connectionId);
        const used = (result as { names?: unknown }).names;
        const name = Array.isArray(used) ? used[0] : undefined;
        if (typeof name === "string" && name !== file.name)
          t.name = renamed(t.name, name);
      },
    };
    return job;
  }

  function oversized(target: UploadTarget, file: File): string | undefined {
    const max = target.maxBytes ?? 0;
    if (max > 0 && file.size > max)
      return `${formatBytes(file.size)} is over the ${formatBytes(max)} upload limit.`;
    return undefined;
  }

  function enqueueUpload(
    target: UploadTarget,
    file: File,
    dir: string,
    name: string,
    ensureDir: (dir: string) => Promise<void>,
    changed: string[],
    batch: number,
  ): Transfer {
    const tooLarge = oversized(target, file);
    const t = add(
      {
        kind: "upload",
        connectionId: target.connectionId,
        batch,
        name,
        dir,
        size: file.size,
        state: tooLarge ? TransferState.Failed : TransferState.Queued,
        error: tooLarge,
        fatal: Boolean(tooLarge),
        keepBoth:
          target.keepBoth === "exclusive" &&
          checkedOnly.has(target.connectionId)
            ? "checked"
            : target.keepBoth,
      },
      uploadJob(target, file, dir, ensureDir, changed),
    );
    return t;
  }

  // mkdirChain creates each folder of a batch once, parents first; a folder
  // that already exists is fine.
  function mkdirChain(target: UploadTarget, root: string) {
    const made = new Map<string, Promise<void>>([[root, Promise.resolve()]]);
    const ensure = (dir: string): Promise<void> => {
      const known = made.get(dir);
      if (known) return known;
      const routeId = target.mkdirRouteId;
      const parent = parentOf(dir);
      const name = dir.slice(parent === "/" ? 1 : parent.length + 1);
      const p = ensure(parent).then(async () => {
        if (!routeId) throw new Error("This browser cannot create folders.");
        try {
          await runAction(
            target.connectionId,
            routeId,
            target.ctx,
            { name },
            { ...target.baseParams, [target.pathParam]: parent },
            "POST",
          );
        } catch (e) {
          if (!(e instanceof ApiError && e.status === 409)) throw e;
        }
      });
      made.set(dir, p);
      // A failed folder is tried again by the next file that needs it.
      p.catch(() => made.delete(dir));
      return p;
    };
    return ensure;
  }

  function upload(target: UploadTarget, dir: string, files: File[]): void {
    const ensure = mkdirChain(target, dir);
    const batch = ++nextBatch;
    for (const file of files)
      enqueueUpload(target, file, dir, file.name, ensure, [dir], batch);
    pump();
    settle(batch);
  }

  function uploadTree(
    target: UploadTarget,
    dir: string,
    tree: PickedFolderTree,
  ): void {
    const ensure = mkdirChain(target, dir);
    const batch = ++nextBatch;
    const changed = (sub: string) => [dir, joinPath(dir, sub)];
    for (const sub of tree.dirs)
      void ensure(joinPath(dir, sub)).catch(() => {});
    for (const { file, relativeDir } of tree.files) {
      const into = joinPath(dir, relativeDir);
      const name = relativeDir ? `${relativeDir}/${file.name}` : file.name;
      enqueueUpload(
        target,
        file,
        into,
        name,
        ensure,
        changed(relativeDir),
        batch,
      );
    }
    if (tree.dirs.length)
      announceWhenCreated(target.connectionId, dir, ensure, tree.dirs);
    pump();
    settle(batch);
  }

  // An empty folder in an upload has no file to report it, so its parent is
  // refreshed once the folders exist.
  function announceWhenCreated(
    connectionId: string,
    dir: string,
    ensure: (dir: string) => Promise<void>,
    dirs: string[],
  ): void {
    void Promise.allSettled(dirs.map((d) => ensure(joinPath(dir, d)))).then(
      () => announce(connectionId, [dir]),
    );
  }

  function download(
    target: TransferTarget,
    path: string,
    name: string,
    size: number,
  ): void {
    const url = routeURL(target.connectionId, target.routeId, target.ctx, {
      ...target.baseParams,
      [target.pathParam]: path,
    });
    if (size > BUFFERED_DOWNLOAD_LIMIT) {
      handOffDownload(url, name);
      add(
        {
          kind: "download",
          connectionId: target.connectionId,
          batch: ++nextBatch,
          name,
          dir: parentOf(path),
          size,
          state: TransferState.Done,
          handedOff: true,
          finishedAt: Date.now(),
        },
        { overwrite: false, keepBoth: false, changed: [], run: async () => {} },
      );
      return;
    }
    add(
      {
        kind: "download",
        connectionId: target.connectionId,
        batch: ++nextBatch,
        name,
        dir: parentOf(path),
        size,
        state: TransferState.Queued,
      },
      {
        overwrite: false,
        keepBoth: false,
        changed: [],
        run: (signal, t) =>
          downloadWithProgress(url, name, signal, (loaded, total) => {
            t.loaded = loaded;
            if (total > 0) t.size = total;
            else if (loaded > t.size) t.size = loaded;
          }),
      },
    );
    pump();
  }

  // Copies or moves entries from one connection's file browser to another's;
  // the server streams the bytes. Listed under the source connection.
  function crossTransfer(
    req: Omit<CrossTransferRequest, "conflict">,
    name: string,
    keepBoth?: Transfer["keepBoth"],
  ): void {
    // Once the server took the job, a retry continues into what it left.
    let started = false;
    const job: Job = {
      overwrite: false,
      keepBoth: false,
      changed: [],
      run: async (signal, t) => {
        const conflict = job.overwrite
          ? "overwrite"
          : job.keepBoth
            ? "keep_both"
            : "fail";
        let landed = false;
        try {
          const st = await runCrossTransfer(
            started ? { ...req, resume: true } : req,
            conflict,
            signal,
            (s) => {
              started = true;
              t.loaded = s.bytes;
              t.files = s.files;
              t.current = s.current;
              landed = landed || s.files + s.folders > 0;
            },
          );
          t.size = st.bytes;
        } finally {
          // Whatever landed shows, even when the transfer then failed.
          if (landed) {
            announce(req.target.connectionId, [req.folder]);
            if (req.mode === "move")
              announce(
                req.source.connectionId,
                req.items.map((i) => parentOf(i.path)),
              );
          }
        }
      },
    };
    add(
      {
        kind: req.mode,
        connectionId: req.source.connectionId,
        batch: ++nextBatch,
        name,
        dir: req.folder,
        size: 0,
        state: TransferState.Queued,
        keepBoth,
        targetConnectionId: req.target.connectionId,
        isDir: req.items.every((i) => i.isDir),
      },
      job,
    );
    pump();
  }

  function cancel(id: string): void {
    const t = find(id);
    if (!t || !isActive(t)) return;
    const job = jobs.get(id);
    if (job?.controller) {
      job.controller.abort();
      return;
    }
    finish(t, TransferState.Cancelled);
    pump();
    settle(t.batch);
  }

  function retry(id: string): void {
    const t = find(id);
    if (!t || isActive(t) || t.state === TransferState.Done || t.fatal) return;
    reported.delete(id);
    t.state = TransferState.Queued;
    t.error = undefined;
    t.loaded = 0;
    pump();
  }

  function replace(id: string): void {
    const t = find(id);
    const job = jobs.get(id);
    if (!t || !job || t.state !== TransferState.Conflict) return;
    job.overwrite = true;
    retry(id);
  }

  function replaceAll(connectionId: string): void {
    for (const t of forConnection(connectionId))
      if (t.state === TransferState.Conflict) replace(t.id);
  }

  function keepBoth(id: string): void {
    const t = find(id);
    const job = jobs.get(id);
    if (!t?.keepBoth || !job || t.state !== TransferState.Conflict) return;
    job.keepBoth = true;
    retry(id);
  }

  function keepBothAll(connectionId: string): void {
    for (const t of forConnection(connectionId))
      if (t.state === TransferState.Conflict) keepBoth(t.id);
  }

  function remove(id: string): void {
    const t = find(id);
    if (!t) return;
    if (isActive(t)) cancel(id);
    transfers.value = transfers.value.filter((x) => x.id !== id);
    jobs.delete(id);
    reported.delete(id);
  }

  function clearFinished(connectionId: string): void {
    for (const t of forConnection(connectionId))
      if (!isActive(t) && t.state !== TransferState.Conflict) remove(t.id);
  }

  function cancelAll(connectionId: string): void {
    for (const t of forConnection(connectionId)) cancel(t.id);
  }

  function dropConnection(connectionId: string): void {
    for (const t of forConnection(connectionId)) remove(t.id);
    checkedOnly.delete(connectionId);
  }

  function reset(): void {
    for (const t of [...transfers.value]) remove(t.id);
    checkedOnly.clear();
    lastChange.value = null;
  }

  registerConnectionCleanup(dropConnection);
  registerSessionCleanup("fileTransfers", reset);

  return {
    transfers,
    lastChange,
    settled,
    running,
    forConnection,
    upload,
    uploadTree,
    download,
    crossTransfer,
    cancel,
    retry,
    replace,
    replaceAll,
    keepBoth,
    keepBothAll,
    remove,
    clearFinished,
    cancelAll,
    reset,
  };
});
