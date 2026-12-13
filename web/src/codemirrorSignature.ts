import {
  StateField,
  type EditorState,
  type Extension,
} from "@codemirror/state";
import { EditorView, showTooltip, type Tooltip } from "@codemirror/view";
import type { CompletionSignature } from "@/types/completion";

export interface SignatureEntry {
  name: string;
  info?: string;
  signatures: CompletionSignature[];
}

// Keyed by the bare callee name, lower-cased for case-insensitive languages.
export type SignatureIndex = Map<string, SignatureEntry>;

export interface CallSite {
  name: string;
  // Position of the opening parenthesis.
  open: number;
  // Zero-based index of the argument the cursor is in.
  argument: number;
}

const LOOKBACK = 4000;

// callAt finds the innermost unclosed call around pos, skipping strings,
// quoted identifiers and comments in the text before it.
export function callAt(text: string, offset = 0): CallSite | null {
  const stack: { open: number; commas: number }[] = [];
  let i = 0;
  while (i < text.length) {
    const c = text[i];
    if (c === "'" || c === '"' || c === "`") {
      const end = text.indexOf(c, i + 1);
      if (end < 0) return null;
      i = end + 1;
      continue;
    }
    if (c === "-" && text[i + 1] === "-") {
      const end = text.indexOf("\n", i);
      if (end < 0) return null;
      i = end + 1;
      continue;
    }
    if (c === "/" && text[i + 1] === "*") {
      const end = text.indexOf("*/", i + 2);
      if (end < 0) return null;
      i = end + 2;
      continue;
    }
    if (c === "(") stack.push({ open: i, commas: 0 });
    else if (c === ")") stack.pop();
    else if (c === "," && stack.length) stack[stack.length - 1].commas += 1;
    else if (c === ";") stack.length = 0;
    i += 1;
  }
  const top = stack.at(-1);
  if (!top) return null;
  const callee = /([A-Za-z_$][\w$]*)\s*$/.exec(text.slice(0, top.open));
  if (!callee) return null;
  return { name: callee[1], open: top.open + offset, argument: top.commas };
}

function lookup(
  index: SignatureIndex,
  name: string,
): SignatureEntry | undefined {
  return index.get(name) ?? index.get(name.toLowerCase());
}

function render(entry: SignatureEntry, argument: number): HTMLElement {
  const dom = document.createElement("div");
  dom.className = "cm-shellcn-signature";
  dom.setAttribute("role", "status");
  for (const sig of entry.signatures) {
    const line = document.createElement("div");
    line.className = "cm-shellcn-signature-line";
    line.append(`${entry.name}(`);
    sig.params.forEach((param, i) => {
      if (i > 0) line.append(", ");
      const span = document.createElement("span");
      span.textContent = param;
      const last = sig.params.at(-1) === "...";
      if (
        i === argument ||
        (last && i === sig.params.length - 1 && argument >= i)
      ) {
        span.className = "cm-shellcn-signature-active";
      }
      line.append(span);
    });
    line.append(")");
    if (sig.returns) {
      const ret = document.createElement("span");
      ret.className = "cm-shellcn-signature-returns";
      ret.textContent = ` → ${sig.returns}`;
      line.append(ret);
    }
    dom.append(line);
  }
  if (entry.info) {
    const info = document.createElement("div");
    info.className = "cm-shellcn-signature-info";
    info.textContent = entry.info;
    dom.append(info);
  }
  return dom;
}

function signatureTooltip(
  state: EditorState,
  index: SignatureIndex,
): Tooltip | null {
  const sel = state.selection.main;
  if (!sel.empty || !index.size) return null;
  const from = Math.max(0, sel.head - LOOKBACK);
  const call = callAt(state.doc.sliceString(from, sel.head), from);
  if (!call) return null;
  const entry = lookup(index, call.name);
  if (!entry) return null;
  return {
    pos: call.open,
    above: true,
    strictSide: false,
    arrow: false,
    create: () => ({ dom: render(entry, call.argument) }),
  };
}

const signatureTheme = EditorView.baseTheme({
  ".cm-shellcn-signature": {
    padding: "4px 8px",
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
    fontSize: "12px",
    maxWidth: "36rem",
  },
  ".cm-shellcn-signature-active": {
    fontWeight: "700",
    textDecoration: "underline",
  },
  ".cm-shellcn-signature-returns": { opacity: "0.7" },
  ".cm-shellcn-signature-info": {
    marginTop: "2px",
    fontFamily: "system-ui, sans-serif",
    opacity: "0.8",
    whiteSpace: "normal",
  },
});

// signatureHelp shows the parameters of the call the cursor is in, with the
// current argument highlighted, while the completion list is not open.
export function signatureHelp(index: SignatureIndex): Extension {
  if (!index.size) return [];
  const field = StateField.define<Tooltip | null>({
    create: (state) => signatureTooltip(state, index),
    update(value, tr) {
      if (!tr.docChanged && !tr.selection) return value;
      return signatureTooltip(tr.state, index);
    },
    provide: (f) => showTooltip.from(f),
  });
  return [field, signatureTheme];
}
