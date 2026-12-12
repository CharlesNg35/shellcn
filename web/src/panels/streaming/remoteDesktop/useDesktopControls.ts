import { computed, ref, watch, type Ref } from "vue";
import { useLocalStorage } from "@vueuse/core";
import type { RemoteDesktopPanelConfig } from "@/types/projection";
import type { KeyCombo } from "./keys";
import type { RemoteDesktopSession } from "./types";
import { useConnectionRate } from "./useConnectionRate";
import { useDesktopFullscreen } from "./useDesktopFullscreen";
import { useDesktopPreferences } from "./useDesktopPreferences";
import { useEscapeChord } from "./useEscapeChord";
import { useRemoteClipboard } from "./useRemoteClipboard";

interface Options {
  connectionId: () => string;
  root: Ref<HTMLElement | null>;
  viewport: Ref<HTMLElement | null>;
  config: Ref<Partial<RemoteDesktopPanelConfig> | undefined>;
  session: () => RemoteDesktopSession | null;
  ready: Ref<boolean>;
  onEscape: () => void;
}

// Toolbar state for a remote desktop panel: display preferences, clipboard,
// special keys, full screen, the keyboard escape chord and throughput. It
// drives whichever session is current and re-applies settings on reconnect.
export function useDesktopControls(opts: Options) {
  const canResize = computed(() => Boolean(opts.config.value?.resize));
  const syncsClipboard = computed(() => Boolean(opts.config.value?.clipboard));
  const prefs = useDesktopPreferences(canResize);
  const clipboardSync = useLocalStorage<Record<string, boolean>>(
    "shellcn.desktop.clipboard-sync",
    {},
  );
  const autoSyncClipboard = computed<boolean>({
    get: () =>
      syncsClipboard.value && clipboardSync.value[opts.connectionId()] === true,
    set(on) {
      const next = { ...clipboardSync.value };
      if (on) next[opts.connectionId()] = true;
      else delete next[opts.connectionId()];
      clipboardSync.value = next;
    },
  });
  const clipboard = useRemoteClipboard(
    opts.session,
    () => autoSyncClipboard.value,
  );
  const clipboardText = ref("");
  const fullscreen = useDesktopFullscreen(opts.root);
  const rate = useConnectionRate(
    () => (opts.ready.value ? (opts.session()?.stats() ?? null) : null),
    opts.ready,
  );

  function apply(session: RemoteDesktopSession | null = opts.session()): void {
    if (!session) return;
    session.setScaleMode(prefs.scaleMode.value);
    session.setQuality(prefs.quality.value);
    session.setViewOnly(prefs.viewOnly.value);
  }

  watch([prefs.scaleMode, prefs.quality, prefs.viewOnly], () => apply(), {
    flush: "post",
  });

  useEscapeChord(opts.viewport, () => {
    opts.session()?.blur();
    opts.onEscape();
  });

  function sendCombo(combo: KeyCombo): void {
    const session = opts.session();
    session?.sendCombo(combo.keys);
    session?.focus();
  }

  async function pasteLocal(): Promise<void> {
    const text = await clipboard.readLocal();
    if (text !== null) clipboardText.value = text;
  }

  return {
    ...prefs,
    canResize,
    syncsClipboard,
    autoSyncClipboard,
    clipboard,
    clipboardText,
    fullscreen,
    rate,
    apply,
    sendCombo,
    pasteLocal,
  };
}
