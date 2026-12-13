export const SLOT_HINT =
  "export the slot first: eval \"$(test/live/slot.sh N env | sed 's/^/export /')\", or run test/live/run.sh N";

// liveSlot reads the slot a run targets. There is no default: a missing slot
// once sent a run to another agent's server and containers.
export function liveSlot(raw: string | undefined): number {
  if (raw === undefined || raw.trim() === "") {
    throw new Error(`live e2e: LIVE_SLOT is not set; ${SLOT_HINT}`);
  }
  const slot = Number(raw);
  if (!Number.isInteger(slot) || slot < 0 || slot > 99) {
    throw new Error(`live e2e: LIVE_SLOT=${raw} is not a slot number (0-99)`);
  }
  return slot;
}
