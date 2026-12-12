import { scanLines, type RegexScan } from "./regexScan";

const scope = globalThis as unknown as {
  onmessage: ((event: MessageEvent<RegexScan>) => void) | null;
  postMessage(message: unknown): void;
};

scope.onmessage = (event) => {
  scanLines(event.data);
  scope.postMessage("done");
};
