import { ref } from "vue";

interface ClipboardTarget {
  sendClipboard(text: string): void;
  typeText(text: string): void;
}

// Moves text between the browser and the remote desktop. Remote copies are
// mirrored to the local clipboard when the browser allows it without a prompt;
// local text reaches the remote either as its clipboard (when the protocol
// syncs one) or typed as keystrokes, which works in any field.
export function useRemoteClipboard(target: () => ClipboardTarget | null) {
  const remoteText = ref("");
  const lastError = ref<string | null>(null);

  async function onRemoteCopy(text: string): Promise<void> {
    remoteText.value = text;
    if (!document.hasFocus() || !navigator.clipboard?.writeText) return;
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // Writing needs focus or a user gesture; the text stays offered in the
      // clipboard panel for an explicit copy.
    }
  }

  async function readLocal(): Promise<string | null> {
    lastError.value = null;
    try {
      return await navigator.clipboard.readText();
    } catch {
      lastError.value =
        "The browser blocked clipboard access. Paste the text into the box instead.";
      return null;
    }
  }

  function send(text: string): void {
    if (text) target()?.sendClipboard(text);
  }

  function type(text: string): void {
    if (text) target()?.typeText(text);
  }

  // Pushes the local clipboard to the remote on focus, but only when the
  // browser already granted read access, so focusing never triggers a prompt.
  async function syncOnFocus(): Promise<void> {
    try {
      const status = await navigator.permissions?.query({
        name: "clipboard-read" as PermissionName,
      });
      if (status?.state !== "granted") return;
      const text = await navigator.clipboard.readText();
      if (text && text !== remoteText.value) send(text);
    } catch {
      // Permission API or clipboard read unsupported: manual paste remains.
    }
  }

  return {
    remoteText,
    lastError,
    onRemoteCopy,
    readLocal,
    send,
    type,
    syncOnFocus,
  };
}
