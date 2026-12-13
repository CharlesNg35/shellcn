const CHANNEL = "shellcn:auth";

function open(): BroadcastChannel | null {
  return typeof BroadcastChannel === "undefined"
    ? null
    : new BroadcastChannel(CHANNEL);
}

// Tabs of one browser share the session cookie, so a sign-in, sign-out or
// switch of user in one tab is announced and the others reload rather than
// keep showing the previous user's state.
export function createAuthChannel(
  currentUserId: () => string,
  onChanged: () => void = () => window.location.reload(),
) {
  const channel = open();
  channel?.addEventListener(
    "message",
    (e: MessageEvent<{ userId: string }>) => {
      if (e.data.userId !== currentUserId()) onChanged();
    },
  );
  return {
    announce(userId: string): void {
      channel?.postMessage({ userId });
    },
  };
}
