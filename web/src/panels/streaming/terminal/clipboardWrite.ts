// Plain-HTTP pages have no async Clipboard API. execCommand("copy") still
// works there, and filling the copy event's clipboardData avoids selecting a
// helper textarea: focus stays put, so the terminal reports no focus change to
// apps that track it (vim, tmux).
export function copyWithCommand(text: string): boolean {
  let filled = false;
  const fill = (event: ClipboardEvent) => {
    if (!event.clipboardData) return;
    event.clipboardData.setData("text/plain", text);
    event.preventDefault();
    // xterm's own copy handler would replace the data with its selection.
    event.stopPropagation();
    filled = true;
  };
  document.addEventListener("copy", fill, { capture: true });
  try {
    return document.execCommand("copy") && filled;
  } catch {
    return false;
  } finally {
    document.removeEventListener("copy", fill, { capture: true });
  }
}

export async function writeClipboardText(text: string): Promise<boolean> {
  if (
    globalThis.isSecureContext === true &&
    typeof navigator.clipboard?.writeText === "function"
  ) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Denied or without user activation; the copy command may still work.
    }
  }
  return copyWithCommand(text);
}
