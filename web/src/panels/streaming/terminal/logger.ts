import type { ILogger } from "@xterm/xterm";

// xterm reports every malformed escape sequence in the remote output (`cat` of a
// binary, a noisy TUI) as an error. That is untrusted remote data, not an app
// fault, so it stays out of the console; real engine errors still surface.
export const terminalLogger: ILogger = {
  trace: () => {},
  debug: () => {},
  info: () => {},
  warn: (message, ...args) => console.warn(message, ...args),
  error: (message, ...args) => {
    if (typeof message === "string" && message.startsWith("Parsing error"))
      return;
    console.error(message, ...args);
  },
};
