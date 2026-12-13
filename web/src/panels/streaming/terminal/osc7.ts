import type { ShellFolder } from "@/stores/shellFolders";

// The OSC a shell reports its working folder with.
export const OSC_FOLDER = 7;

const MAX_PATH = 4096;
const MAX_HOST = 253;

// C0, DEL and C1 controls, and bidi overrides and isolates, which would let a
// report forge or reorder what the breadcrumb shows.
function hasUnsafeChar(text: string): boolean {
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (
      code < 0x20 ||
      (code >= 0x7f && code <= 0x9f) ||
      (code >= 0x202a && code <= 0x202e) ||
      (code >= 0x2066 && code <= 0x2069)
    )
      return true;
  }
  return false;
}

// parseOsc7 reads an OSC 7 report (file://host/percent-encoded/path). The
// query and fragment are not part of the path, and the path is decoded once.
export function parseOsc7(data: string): ShellFolder | null {
  if (!data.startsWith("file://")) return null;
  const rest = data.slice("file://".length);
  const slash = rest.indexOf("/");
  if (slash < 0) return null;
  const host = rest.slice(0, slash).toLowerCase();
  let raw = rest.slice(slash);
  const end = raw.search(/[?#]/);
  if (end >= 0) raw = raw.slice(0, end);
  let path = raw;
  try {
    path = decodeURIComponent(raw);
  } catch {
    // A shell that does not percent-encode sends the path as is.
  }
  if (path.length > MAX_PATH || host.length > MAX_HOST) return null;
  if (hasUnsafeChar(path) || hasUnsafeChar(host)) return null;
  return { host, path };
}

// SHELL_INTEGRATION makes bash and zsh report their folder after every
// command; a plain POSIX sh has no prompt hook, so there it reports after
// each cd. It names no host, and sending it twice changes nothing. It runs
// after any hook already there (a vte.sh or dotfile one that names the host),
// so the last report on each prompt is ShellCN's; a newline joins it to a
// PROMPT_COMMAND that may end in ";", and bash 5.1's array form gets a new
// element (through eval, as dash cannot parse the array syntax). The leading space keeps it out of history only where the shell
// ignores space-prefixed lines (bash HISTCONTROL=ignorespace, zsh
// HIST_IGNORE_SPACE); deleting the entry afterwards would hit the user's own
// previous command whenever the line was not recorded.
export const SHELL_INTEGRATION =
  " __shellcn_osc7() { printf '\\033]7;file://%s\\033\\\\' \"$PWD\"; };" +
  " if [ -n \"$ZSH_VERSION\" ]; then eval 'precmd_functions=(${precmd_functions:#__shellcn_osc7} __shellcn_osc7)';" +
  ' elif [ -n "$BASH_VERSION" ]; then case "${PROMPT_COMMAND[*]}" in *__shellcn_osc7*) ;;' +
  ' *) case "$(declare -p PROMPT_COMMAND 2>/dev/null)" in "declare -a"*) eval \'PROMPT_COMMAND+=(__shellcn_osc7)\';;' +
  " *) PROMPT_COMMAND=${PROMPT_COMMAND:+$PROMPT_COMMAND$'\\n'}__shellcn_osc7;; esac;; esac;" +
  ' else cd() { command cd "$@" && __shellcn_osc7; }; fi;' +
  " __shellcn_osc7";

// Lines for a shell's startup file, for every new session.
// fish reports its own folder, with the host name, whenever PWD changes;
// reporting on the prompt instead comes after it.
export const SHELL_RC_SNIPPETS = {
  "bash / zsh (~/.bashrc, ~/.zshrc)": SHELL_INTEGRATION.trim(),
  "fish (~/.config/fish/config.fish)":
    "function __shellcn_osc7 --on-event fish_prompt; printf '\\e]7;file://%s\\e\\\\' $PWD; end; __shellcn_osc7",
} as const;
