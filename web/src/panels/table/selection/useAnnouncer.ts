import { nextTick, ref } from "vue";

// useAnnouncer feeds a polite live region: screen readers speak each message
// once, and the same message twice in a row is spoken again.
export function useAnnouncer() {
  const message = ref("");
  function announce(text: string): void {
    message.value = "";
    void nextTick(() => {
      message.value = text;
    });
  }
  return { message, announce };
}
