export const LOG_LEVELS = ["error", "warn", "info", "debug"] as const;
export type LogLevel = (typeof LOG_LEVELS)[number];

const KEYED =
  /(?:^|[\s{,])"?(?:level|lvl|severity|loglevel)"?\s*[:=]\s*"?([a-z]+)/i;
const TOKEN =
  /(?:^|[\s[(|])(FATAL|PANIC|CRIT(?:ICAL)?|EMERG|ALERT|ERROR|ERR|WARN(?:ING)?|NOTICE|INFO|DEBUG|DBG|TRACE)(?=[\s\]):|]|$)/;
const BRACKETED =
  /\[(fatal|panic|critical|error|err|warn|warning|notice|info|debug|trace)\]/i;
const KLOG = /^([IWEF])\d{4} /;

const ALIASES: Record<string, LogLevel> = {
  fatal: "error",
  panic: "error",
  crit: "error",
  critical: "error",
  emerg: "error",
  alert: "error",
  error: "error",
  err: "error",
  e: "error",
  f: "error",
  warn: "warn",
  warning: "warn",
  w: "warn",
  notice: "info",
  info: "info",
  information: "info",
  i: "info",
  debug: "debug",
  dbg: "debug",
  trace: "debug",
};

const SCAN_LIMIT = 300;

// Recognizes the common shapes: logfmt/JSON level keys, upper-case level
// tokens, bracketed levels and klog's single-letter prefix. Lower-case bare
// words are ignored so a message that merely mentions "error" stays unlevelled.
export function detectLevel(text: string): LogLevel | undefined {
  const head = text.length > SCAN_LIMIT ? text.slice(0, SCAN_LIMIT) : text;
  const keyed = KEYED.exec(head);
  if (keyed) {
    const level = ALIASES[keyed[1].toLowerCase()];
    if (level) return level;
  }
  const klog = KLOG.exec(head);
  if (klog) return ALIASES[klog[1].toLowerCase()];
  const token = TOKEN.exec(head) ?? BRACKETED.exec(head);
  return token ? ALIASES[token[1].toLowerCase()] : undefined;
}
