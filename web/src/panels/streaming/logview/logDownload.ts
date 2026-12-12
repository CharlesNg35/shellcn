import { exportText, type LogLine } from "./logLine";

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

export function logFileName(base: string | undefined, at = new Date()): string {
  const slug =
    (base ?? "")
      .trim()
      .replace(/[^\w.-]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 80) || "logs";
  const stamp = `${at.getFullYear()}${pad(at.getMonth() + 1)}${pad(at.getDate())}-${pad(at.getHours())}${pad(at.getMinutes())}${pad(at.getSeconds())}`;
  return `${slug}-${stamp}.log`;
}

export function logFileText(lines: LogLine[], timestamps: boolean): string {
  if (!lines.length) return "";
  return `${lines.map((line) => exportText(line, timestamps)).join("\n")}\n`;
}

// The anchor must be attached and the object URL kept alive briefly: some
// engines abort a download from a detached link or an already revoked URL.
export function saveText(text: string, filename: string): void {
  const url = URL.createObjectURL(
    new Blob([text], { type: "text/plain;charset=utf-8" }),
  );
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.rel = "noopener";
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
