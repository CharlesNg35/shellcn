// Maps a file (by extension/MIME) to a built-in preview viewer. Data-driven and
// extensible — a new viewer is a one-time core addition, reused by every
// filesystem plugin.

import type { FileEntry } from "@/types/projection";
import { naturalCompare } from "@/lib/naturalCompare";

export type ViewerKind =
  "code" | "image" | "pdf" | "audio" | "video" | "download";

const EXT: Record<string, ViewerKind> = {};
const add = (kind: ViewerKind, exts: string[]) =>
  exts.forEach((e) => (EXT[e] = kind));

add("code", [
  "txt",
  "log",
  "md",
  "markdown",
  "mdx",
  "json",
  "jsonc",
  "jsonl",
  "yaml",
  "yml",
  "toml",
  "ini",
  "conf",
  "config",
  "env",
  "properties",
  "editorconfig",
  "gitignore",
  "sh",
  "bash",
  "zsh",
  "fish",
  "ps1",
  "py",
  "go",
  "ts",
  "tsx",
  "js",
  "jsx",
  "sql",
  "rb",
  "rs",
  "java",
  "c",
  "h",
  "cpp",
  "cs",
  "php",
  "xml",
  "html",
  "css",
  "scss",
  "less",
  "csv",
  "tsv",
  "graphql",
  "gql",
  "proto",
  "tf",
  "hcl",
  "tfvars",
  "nginx",
  "service",
  "socket",
  "timer",
  "dockerfile",
]);
add("image", [
  "png",
  "jpg",
  "jpeg",
  "gif",
  "webp",
  "svg",
  "bmp",
  "ico",
  "avif",
]);
add("pdf", ["pdf"]);
add("audio", ["mp3", "wav", "ogg", "oga", "flac", "m4a", "aac", "opus"]);
add("video", ["mp4", "webm", "ogv", "mov", "mkv", "m4v", "avi"]);

const CODE_LANG: Record<string, string> = {
  yml: "yaml",
  yaml: "yaml",
  json: "json",
  jsonc: "json",
  jsonl: "json",
  sql: "sql",
  sh: "shell",
  bash: "shell",
  zsh: "shell",
  fish: "shell",
  ps1: "powershell",
  toml: "toml",
  ini: "ini",
  conf: "ini",
  config: "ini",
  env: "ini",
  properties: "properties",
  editorconfig: "properties",
  gitignore: "properties",
  service: "properties",
  socket: "properties",
  timer: "properties",
  dockerfile: "dockerfile",
  nginx: "nginx",
  xml: "xml",
  html: "xml",
};

export function extensionOf(name: string): string {
  const base = name.split("/").pop() ?? name;
  if (base.toLowerCase() === "dockerfile") return "dockerfile";
  if (base.startsWith(".") && base.indexOf(".", 1) === -1) {
    return base.slice(1).toLowerCase();
  }
  const dot = base.lastIndexOf(".");
  return dot > 0 ? base.slice(dot + 1).toLowerCase() : "";
}

export function viewerFor(name: string, mime?: string): ViewerKind {
  if (mime) {
    if (mime.startsWith("image/")) return "image";
    if (mime.startsWith("audio/")) return "audio";
    if (mime.startsWith("video/")) return "video";
    if (mime === "application/pdf" || mime === "application/x-pdf")
      return "pdf";
    if (
      mime.startsWith("text/") ||
      mime.includes("json") ||
      mime.includes("xml") ||
      mime.includes("yaml") ||
      mime.includes("toml") ||
      mime === "application/javascript" ||
      mime === "application/x-sh" ||
      mime === "application/graphql"
    ) {
      return "code";
    }
  }
  return EXT[extensionOf(name)] ?? "download";
}

export function languageFor(name: string): string {
  return CODE_LANG[extensionOf(name)] ?? "plaintext";
}

// Lucide icon per file kind. Specific extensions win; otherwise the preview
// viewer category picks a sensible default. Folders are handled by the caller.
const ICON_BY_EXT: Record<string, string> = {
  json: "file-json",
  jsonc: "file-json",
  jsonl: "file-json",
  yaml: "file-cog",
  yml: "file-cog",
  toml: "file-cog",
  ini: "file-cog",
  conf: "file-cog",
  config: "file-cog",
  env: "file-cog",
  properties: "file-cog",
  editorconfig: "file-cog",
  service: "file-cog",
  socket: "file-cog",
  timer: "file-cog",
  xml: "code-xml",
  html: "code-xml",
  sh: "file-terminal",
  bash: "file-terminal",
  zsh: "file-terminal",
  fish: "file-terminal",
  ps1: "file-terminal",
  sql: "database",
  csv: "file-spreadsheet",
  tsv: "file-spreadsheet",
  txt: "file-text",
  log: "file-text",
  md: "file-text",
  markdown: "file-text",
  mdx: "file-text",
  dockerfile: "container",
};

const ICON_BY_VIEWER: Record<ViewerKind, string> = {
  code: "file-code",
  image: "file-image",
  pdf: "file-text",
  audio: "file-audio",
  video: "file-video",
  download: "file",
};

const ARCHIVE_EXT = new Set([
  "zip",
  "tar",
  "gz",
  "tgz",
  "bz2",
  "tbz2",
  "xz",
  "7z",
  "rar",
  "zst",
  "lz",
  "lzma",
]);
const KEY_EXT = new Set([
  "key",
  "pem",
  "crt",
  "cer",
  "pub",
  "p12",
  "pfx",
  "keystore",
  "asc",
  "gpg",
]);

export function iconFor(name: string, isDir: boolean): string {
  if (isDir) return "folder";
  const ext = extensionOf(name);
  if (ICON_BY_EXT[ext]) return ICON_BY_EXT[ext];
  if (ARCHIVE_EXT.has(ext)) return "file-archive";
  if (KEY_EXT.has(ext)) return "file-key";
  return ICON_BY_VIEWER[viewerFor(name)];
}

export function isPreviewable(name: string, mime?: string): boolean {
  return viewerFor(name, mime) !== "download";
}

function dateMs(iso?: string): number {
  if (!iso) return 0;
  const ms = Date.parse(iso);
  return Number.isNaN(ms) ? 0 : ms;
}

let dateFormat: Intl.DateTimeFormat | undefined;

// One shared formatter: building one per row made scrolling a long list slow.
export function formatDate(iso?: string): string {
  const ms = dateMs(iso);
  if (!ms) return "—";
  dateFormat ??= new Intl.DateTimeFormat(undefined, {
    dateStyle: "short",
    timeStyle: "short",
  });
  return dateFormat.format(ms);
}

export type FileSortKey =
  | "name"
  | "kind"
  | "size"
  | "modified"
  | "mode"
  | "owner";

function permissionBits(mode?: string): string {
  return mode?.slice(-9) ?? "";
}

// Sorts entries with directories grouped first (always), then by the chosen key
// and direction; ties fall back to name so ordering is stable.
export function sortEntries(
  entries: FileEntry[],
  key: FileSortKey,
  dir: "asc" | "desc",
): FileEntry[] {
  const sign = dir === "asc" ? 1 : -1;
  return [...entries].sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    let cmp: number;
    if (key === "size") cmp = (a.size ?? 0) - (b.size ?? 0);
    else if (key === "modified") cmp = dateMs(a.modTime) - dateMs(b.modTime);
    else if (key === "mode")
      cmp = permissionBits(a.mode).localeCompare(permissionBits(b.mode));
    else if (key === "owner")
      cmp = naturalCompare(ownerLabel(a), ownerLabel(b));
    else if (key === "kind") cmp = naturalCompare(kindLabel(a), kindLabel(b));
    else cmp = naturalCompare(a.name, b.name);
    if (cmp === 0) cmp = naturalCompare(a.name, b.name);
    return cmp * sign;
  });
}

export { formatBytes } from "@/lib/format";

export function ownerLabel(entry: FileEntry): string {
  if (!entry.owner) return "";
  return entry.group && entry.group !== entry.owner
    ? `${entry.owner}:${entry.group}`
    : entry.owner;
}

export function isHidden(entry: FileEntry): boolean {
  return entry.name.startsWith(".");
}

// octalMode turns a permission string (ls style "drwxr-x---" or Go's FileMode
// form) into a 4-digit octal mode, or null when it can't be read.
export function octalMode(mode?: string): string | null {
  const perms = mode?.slice(-9);
  if (!perms || !/^[r-][w-][xsS-][r-][w-][xsS-][r-][w-][xtT-]$/.test(perms))
    return null;
  let bits = 0;
  for (let i = 0; i < 9; i++) {
    if (!"-ST".includes(perms[i]!)) bits |= 1 << (8 - i);
  }
  const prefix = mode!.slice(0, -9);
  let special = 0;
  if ("sS".includes(perms[2]!) || prefix.includes("u")) special |= 4;
  if ("sS".includes(perms[5]!) || prefix.includes("g")) special |= 2;
  if ("tT".includes(perms[8]!) || prefix.includes("t")) special |= 1;
  return `${special}${bits.toString(8).padStart(3, "0")}`;
}

const KIND_BY_EXT: Record<string, string> = {
  json: "JSON",
  jsonc: "JSON",
  jsonl: "JSON Lines",
  yaml: "YAML",
  yml: "YAML",
  toml: "TOML",
  md: "Markdown",
  markdown: "Markdown",
  csv: "CSV",
  tsv: "TSV",
  sql: "SQL",
  sh: "Shell script",
  bash: "Shell script",
  zsh: "Shell script",
  py: "Python",
  go: "Go",
  ts: "TypeScript",
  tsx: "TypeScript",
  js: "JavaScript",
  jsx: "JavaScript",
  html: "HTML",
  xml: "XML",
  log: "Log",
  txt: "Text",
  pdf: "PDF",
  dockerfile: "Dockerfile",
};

const KIND_BY_VIEWER: Record<ViewerKind, string> = {
  code: "Text",
  image: "Image",
  pdf: "PDF",
  audio: "Audio",
  video: "Video",
  download: "File",
};

// A short human name for what an entry is, for the Kind column.
export function kindLabel(entry: FileEntry): string {
  if (entry.symlink !== undefined && entry.symlink !== "")
    return entry.isDir ? "Folder link" : "Link";
  if (entry.isDir) return "Folder";
  const ext = extensionOf(entry.name);
  if (KIND_BY_EXT[ext]) return KIND_BY_EXT[ext];
  if (ARCHIVE_EXT.has(ext)) return "Archive";
  if (KEY_EXT.has(ext)) return "Key or certificate";
  const viewer = viewerFor(entry.name, entry.mime);
  if (viewer === "download" && ext) return `${ext.toUpperCase()} file`;
  return KIND_BY_VIEWER[viewer];
}

// The icon for an entry, telling links apart from what they point to.
export function entryIcon(entry: FileEntry): string {
  if (entry.symlink) return entry.isDir ? "folder-symlink" : "file-symlink";
  return iconFor(entry.name, entry.isDir);
}
