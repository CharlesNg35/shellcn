import { ref } from "vue";

interface ClipboardTarget {
  sendClipboard(text: string): void;
  typeText(text: string): void;
}

// Moves text between the browser and the remote desktop. Local text reaches
// the remote either as its clipboard (when the protocol syncs one) or typed as
// keystrokes. Automatic sync (remote copies written to the local clipboard,
// the local clipboard pushed on focus) runs only when autoSync is on, since a
// hostile remote could otherwise read or overwrite the user's clipboard.
export function useRemoteClipboard(
  target: () => ClipboardTarget | null,
  autoSync: () => boolean,
) {
  const remoteText = ref("");
  const lastError = ref<string | null>(null);

  async function onRemoteCopy(text: string): Promise<void> {
    remoteText.value = text;
    if (!autoSync() || !document.hasFocus() || !navigator.clipboard?.writeText)
      return;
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
    if (!autoSync()) return;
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
