import {
  cancelCrossTransfer,
  crossTransferStatus,
  startCrossTransfer,
  type CrossTransferRequest,
  type CrossTransferStatus,
  type TransferConflict,
} from "@/api/transfers";

export const CROSS_TRANSFER_POLL_MS = 500;

// A transfer the server ended as failed; final when retrying cannot help.
export class CrossTransferFailed extends Error {
  readonly final: boolean;
  constructor(message: string, final: boolean) {
    super(message);
    this.final = final;
  }
}

function wait(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal.addEventListener("abort", () => {
      clearTimeout(timer);
      resolve();
    });
  });
}

// Starts a transfer between two connections on the server and follows it to
// its end, reporting progress. Aborting the signal cancels it on the server.
// A transfer the server ended as cancelled rejects with an AbortError.
export async function runCrossTransfer(
  req: Omit<CrossTransferRequest, "conflict">,
  conflict: TransferConflict,
  signal: AbortSignal,
  onStatus: (st: CrossTransferStatus) => void,
): Promise<CrossTransferStatus> {
  const id = await startCrossTransfer({ ...req, conflict });
  const cancel = () => void cancelCrossTransfer(id).catch(() => {});
  signal.addEventListener("abort", cancel, { once: true });
  try {
    for (;;) {
      await wait(CROSS_TRANSFER_POLL_MS, signal);
      if (signal.aborted) throw new DOMException("cancelled", "AbortError");
      const st = await crossTransferStatus(id, signal);
      onStatus(st);
      if (!st.done) continue;
      if (st.outcome === "cancelled")
        throw new DOMException("cancelled", "AbortError");
      if (st.outcome === "failed")
        throw new CrossTransferFailed(
          st.error || "The transfer failed.",
          Boolean(st.final),
        );
      return st;
    }
  } finally {
    signal.removeEventListener("abort", cancel);
  }
}
