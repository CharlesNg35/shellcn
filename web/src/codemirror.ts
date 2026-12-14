import {
  defaultKeymap,
  history,
  historyKeymap,
  indentWithTab,
} from "@codemirror/commands";
import { MergeView, unifiedMergeView } from "@codemirror/merge";
import { closeBrackets, closeBracketsKeymap } from "@codemirror/autocomplete";
import { lintGutter, setDiagnostics, type Diagnostic } from "@codemirror/lint";
import { javascript } from "@codemirror/lang-javascript";
import { json } from "@codemirror/lang-json";
import {
  Cassandra,
  MariaSQL,
  MSSQL,
  MySQL,
  PLSQL,
  PostgreSQL,
  sql,
  SQLite,
  type SQLDialect,
} from "@codemirror/lang-sql";
import { yaml } from "@codemirror/lang-yaml";
import {
  bracketMatching,
  defaultHighlightStyle,
  foldGutter,
  foldKeymap,
  HighlightStyle,
  indentOnInput,
  StreamLanguage,
  syntaxHighlighting,
} from "@codemirror/language";
import {
  highlightSelectionMatches,
  openSearchPanel,
  search,
  searchKeymap,
} from "@codemirror/search";
import {
  Compartment,
  EditorState,
  Prec,
  RangeSetBuilder,
  StateEffect,
  StateField,
  type Extension,
} from "@codemirror/state";
import {
  Decoration,
  type DecorationSet,
  type KeyBinding,
  crosshairCursor,
  drawSelection,
  dropCursor,
  highlightActiveLine,
  highlightActiveLineGutter,
  highlightSpecialChars,
  keymap,
  lineNumbers,
  rectangularSelection,
  EditorView,
} from "@codemirror/view";
import type { CompletionCatalog } from "@/types/completion";
import { completionExtension } from "./codemirrorCompletion";
import { tags } from "@lezer/highlight";
import { editorKeymapSync } from "./codemirrorKeymap";
import { changeReporter, docText } from "./codemirrorChange";
import { dockerFile } from "@codemirror/legacy-modes/mode/dockerfile";
import { http } from "@codemirror/legacy-modes/mode/http";
import { nginx } from "@codemirror/legacy-modes/mode/nginx";
import { powerShell } from "@codemirror/legacy-modes/mode/powershell";
import { properties } from "@codemirror/legacy-modes/mode/properties";
import { shell } from "@codemirror/legacy-modes/mode/shell";
import { toml } from "@codemirror/legacy-modes/mode/toml";
import { xml } from "@codemirror/legacy-modes/mode/xml";
import {
  DiffMode,
  type DiffMode as ProjectionDiffMode,
} from "@/types/projection";

export interface CodeMirrorEditor {
  view: EditorView;
  keymapMode: Compartment;
  language: Compartment;
  readOnly: Compartment;
  theme: Compartment;
  completions: Compartment;
  // Delivers a change onChange is still holding back for a large document.
  flushChange: () => void;
}

export interface CodeMirrorOptions {
  value: string;
  language?: string;
  readOnly?: boolean;
  ariaLabel?: string;
  completions?: CompletionCatalog;
  // Bindings that win over the default keymap, e.g. Mod-Enter to run.
  keys?: KeyBinding[];
  // Code editing extras for editors people write in: bracket closing,
  // folding, multiple cursors, Tab to indent.
  authoring?: boolean;
  // Fold markers for reading nested documents in a read-only view.
  folding?: boolean;
  // On a large document this is held back until typing pauses (see
  // codemirrorChange); onDocChanged fires on every change.
  onChange?: (value: string) => void;
  // Cheaper than onChange for large documents: the caller reads the text
  // only when it needs it.
  onDocChanged?: () => void;
  onSelectionChange?: () => void;
}

export type EditorMarkKind = "error" | "executed";

export interface EditorMark {
  from: number;
  to: number;
  kind: EditorMarkKind;
  // Line marks highlight every line from `from` to `to`.
  line?: boolean;
  // Error marks become diagnostics with this message (hover, F8).
  message?: string;
}

export type CodeMirrorDiffMode = ProjectionDiffMode;

export interface CodeMirrorDiffView {
  destroy: () => void;
  syncTheme: () => void;
}

export interface CodeMirrorDiffOptions {
  original: string;
  modified: string;
  language?: string;
  mode?: CodeMirrorDiffMode;
  collapseUnchanged?: boolean;
}

export interface HighlightPalette {
  keyword: string; // keywords, modifiers
  func: string; // function names, labels
  property: string; // YAML keys, object props, tags, attribute names
  string: string; // strings + YAML plain scalar values
  number: string; // numbers, booleans, null, constants
  type: string; // type names, classes, namespaces
  operator: string; // operators, regexp, escapes, URLs
  comment: string; // comments, doc markers
  variable: string; // identifiers, punctuation (≈ foreground)
  invalid: string;
}

// Includes `content`, lang-yaml's tag for plain scalar values.
function buildHighlight(c: HighlightPalette): Extension {
  return syntaxHighlighting(
    HighlightStyle.define([
      {
        tag: [
          tags.keyword,
          tags.controlKeyword,
          tags.operatorKeyword,
          tags.moduleKeyword,
          tags.definitionKeyword,
          tags.modifier,
          tags.self,
        ],
        color: c.keyword,
      },
      {
        tag: [tags.function(tags.variableName), tags.labelName],
        color: c.func,
      },
      {
        tag: [
          tags.propertyName,
          tags.attributeName,
          tags.tagName,
          tags.macroName,
          tags.character,
          tags.deleted,
        ],
        color: c.property,
      },
      {
        tag: [
          tags.string,
          tags.content,
          tags.attributeValue,
          tags.inserted,
          tags.special(tags.string),
        ],
        color: c.string,
      },
      { tag: [tags.number, tags.bool, tags.null, tags.atom], color: c.number },
      {
        tag: [
          tags.typeName,
          tags.className,
          tags.namespace,
          tags.annotation,
          tags.changed,
        ],
        color: c.type,
      },
      {
        tag: [
          tags.operator,
          tags.derefOperator,
          tags.regexp,
          tags.escape,
          tags.url,
          tags.link,
        ],
        color: c.operator,
      },
      { tag: tags.comment, color: c.comment, fontStyle: "italic" },
      { tag: tags.meta, color: c.comment },
      {
        tag: [
          tags.variableName,
          tags.punctuation,
          tags.separator,
          tags.brace,
          tags.squareBracket,
          tags.angleBracket,
          tags.paren,
        ],
        color: c.variable,
      },
      { tag: tags.invalid, color: c.invalid },
    ]),
  );
}

// Token colours keep 4.5:1 on every layer the editor paints under text
// (active line, selection, bracket and search matches); codemirror.test.ts
// checks each combination.
export const lightTokens: HighlightPalette = {
  keyword: "#841e81",
  func: "#1c47a3",
  property: "#902822",
  string: "#265727",
  number: "#694700",
  type: "#5f4300",
  operator: "#00546c",
  comment: "#4a4d54",
  variable: "#383a42",
  invalid: "#902822",
};

export const darkTokens: HighlightPalette = {
  keyword: "#ddadea",
  func: "#8cc6f5",
  property: "#f1acb2",
  string: "#a6cf8a",
  number: "#e5bb98",
  type: "#e5c07b",
  operator: "#84cfd8",
  comment: "#b7bec9",
  variable: "#c3c9d3",
  invalid: "#f1acb2",
};

const editorSetup: Extension = [
  lineNumbers(),
  highlightActiveLineGutter(),
  highlightSpecialChars(),
  history(),
  drawSelection(),
  dropCursor(),
  indentOnInput(),
  syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
  bracketMatching(),
  highlightActiveLine(),
  highlightSelectionMatches(),
  search({ top: true }),
  keymap.of([...searchKeymap, ...defaultKeymap, ...historyKeymap]),
];

const setMarksEffect = StateEffect.define<EditorMark[]>();

const markDecorations: Record<EditorMarkKind, Decoration> = {
  error: Decoration.mark({ class: "cm-shellcn-error-mark" }),
  executed: Decoration.mark({ class: "cm-shellcn-executed-mark" }),
};

const lineDecorations: Record<EditorMarkKind, Decoration> = {
  error: Decoration.line({ class: "cm-shellcn-error-line" }),
  executed: Decoration.line({ class: "cm-shellcn-executed-line" }),
};

function buildMarks(state: EditorState, marks: EditorMark[]): DecorationSet {
  const length = state.doc.length;
  const ranges = marks
    .filter((m) => m.line || !(m.kind === "error" && m.message))
    .flatMap((m) => {
      const from = Math.max(0, Math.min(m.from, length));
      const to = Math.max(from, Math.min(m.to, length));
      if (m.line) {
        const first = state.doc.lineAt(from).number;
        const last = state.doc.lineAt(to).number;
        return Array.from({ length: last - first + 1 }, (_, i) => {
          const at = state.doc.line(first + i).from;
          return { from: at, to: at, deco: lineDecorations[m.kind] };
        });
      }
      return to > from ? [{ from, to, deco: markDecorations[m.kind] }] : [];
    })
    .sort((a, b) => a.from - b.from || a.to - b.to);
  const builder = new RangeSetBuilder<Decoration>();
  for (const r of ranges) builder.add(r.from, r.to, r.deco);
  return builder.finish();
}

// Marks clear on the next edit: positions from a past run no longer apply.
const marksField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(value, tr) {
    for (const effect of tr.effects) {
      if (effect.is(setMarksEffect)) return buildMarks(tr.state, effect.value);
    }
    return tr.docChanged ? Decoration.none : value;
  },
  provide: (field) => EditorView.decorations.from(field),
});

// Faint on purpose: they stack under syntax colours with the active line,
// selection and search marks (the wavy underline carries the error).
export const markLayers = {
  errorMark: "rgba(239, 68, 68, 0.1)",
  errorLine: "rgba(239, 68, 68, 0.07)",
  executedMark: "rgba(59, 130, 246, 0.08)",
  executedLine: "rgba(59, 130, 246, 0.05)",
};

const marksTheme = EditorView.baseTheme({
  ".cm-shellcn-error-mark": {
    textDecoration: "underline wavy #ef4444",
    textDecorationSkipInk: "none",
    backgroundColor: markLayers.errorMark,
  },
  ".cm-lintRange.cm-shellcn-error-mark": { backgroundImage: "none" },
  ".cm-shellcn-error-line": { backgroundColor: markLayers.errorLine },
  ".cm-shellcn-executed-mark": { backgroundColor: markLayers.executedMark },
  ".cm-shellcn-executed-line": { backgroundColor: markLayers.executedLine },
});

export interface EditorPalette {
  background: string;
  foreground: string;
  caret: string;
  selection: string;
  selectionFocused: string;
  gutterForeground: string;
  gutterBorder: string;
  activeLine: string;
  activeLineGutterForeground: string;
  activeLineGutterBackground: string;
  matchingBracket: string;
  scrollbarThumb: string;
  scrollbarThumbHover: string;
  tooltipBackground: string;
  tooltipForeground: string;
  tooltipBorder: string;
  tooltipShadow: string;
  completionSelected: string;
  completionSelectedForeground: string;
  completionDetail: string;
  completionMatched: string;
  searchMatch: string;
  searchMatchSelected: string;
  executedRail: string;
}

const monoFont = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";

// Match CodeMirror's selector specificity so these theme colors win cleanly.
function editorTheme(c: EditorPalette, dark: boolean): Extension {
  return EditorView.theme(
    {
      "&": {
        height: "100%",
        color: c.foreground,
        backgroundColor: c.background,
      },
      ".cm-scroller": {
        fontFamily: monoFont,
        fontSize: "12px",
        lineHeight: "1.65",
        scrollbarWidth: "thin",
        scrollbarColor: `${c.scrollbarThumb} transparent`,
      },
      ".cm-scroller::-webkit-scrollbar": { width: "8px", height: "8px" },
      ".cm-scroller::-webkit-scrollbar-thumb": {
        backgroundColor: c.scrollbarThumb,
        borderRadius: "999px",
        border: "2px solid transparent",
        backgroundClip: "padding-box",
      },
      ".cm-scroller::-webkit-scrollbar-track": { background: "transparent" },
      ".cm-scroller::-webkit-scrollbar-corner": { background: "transparent" },
      ".cm-scroller::-webkit-scrollbar-thumb:hover": {
        backgroundColor: c.scrollbarThumbHover,
      },
      ".cm-content": {
        minHeight: "100%",
        padding: "12px 0",
        caretColor: c.caret,
      },
      ".cm-line": { padding: "0 16px" },
      ".cm-gutters": {
        color: c.gutterForeground,
        backgroundColor: c.background,
        borderRight: `1px solid ${c.gutterBorder}`,
      },
      ".cm-activeLine": { backgroundColor: c.activeLine },
      // The tint alone is too faint to find the run statement; the rail is
      // the cue, the tint only groups its lines.
      ".cm-line.cm-shellcn-executed-line": {
        boxShadow: `inset 2px 0 0 ${c.executedRail}`,
      },
      ".cm-activeLineGutter": {
        color: c.activeLineGutterForeground,
        backgroundColor: c.activeLineGutterBackground,
      },
      "&.cm-focused": { outline: "none" },
      ".cm-cursor, .cm-dropCursor": {
        borderLeftColor: c.caret,
        borderLeftWidth: "2px",
      },
      ".cm-selectionBackground, .cm-content ::selection": {
        backgroundColor: c.selection,
      },
      "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground":
        {
          backgroundColor: c.selectionFocused,
        },
      "&.cm-focused .cm-matchingBracket": {
        backgroundColor: c.matchingBracket,
        outline: `1px solid ${c.caret}`,
        borderRadius: "2px",
      },
      "&.cm-focused .cm-nonmatchingBracket": {
        backgroundColor: "transparent",
        color: "#ef4444",
      },
      ".cm-tooltip": {
        border: `1px solid ${c.tooltipBorder}`,
        borderRadius: "8px",
        backgroundColor: c.tooltipBackground,
        color: c.tooltipForeground,
        boxShadow: c.tooltipShadow,
        overflow: "hidden",
      },
      ".cm-tooltip .cm-tooltip-arrow:before": {
        borderTopColor: c.tooltipBorder,
        borderBottomColor: c.tooltipBorder,
      },
      ".cm-tooltip .cm-tooltip-arrow:after": {
        borderTopColor: c.tooltipBackground,
        borderBottomColor: c.tooltipBackground,
      },
      ".cm-tooltip.cm-tooltip-autocomplete > ul": {
        fontFamily: monoFont,
        fontSize: "12px",
        maxHeight: "14em",
        minWidth: "14em",
        padding: "4px",
      },
      ".cm-tooltip.cm-tooltip-autocomplete > ul > li": {
        padding: "2px 8px",
        lineHeight: "1.5",
        borderRadius: "4px",
      },
      ".cm-tooltip-autocomplete ul li[aria-selected]": {
        backgroundColor: c.completionSelected,
        color: c.completionSelectedForeground,
      },
      ".cm-completionIcon": { color: c.completionDetail, opacity: "0.8" },
      ".cm-completionDetail": {
        color: c.completionDetail,
        fontStyle: "italic",
      },
      ".cm-completionMatchedText": {
        color: c.completionMatched,
        textDecoration: "none",
        fontWeight: "600",
      },
      ".cm-tooltip-autocomplete ul li[aria-selected] .cm-completionIcon, .cm-tooltip-autocomplete ul li[aria-selected] .cm-completionDetail, .cm-tooltip-autocomplete ul li[aria-selected] .cm-completionMatchedText":
        {
          color: "inherit",
          opacity: "1",
        },
      ".cm-panels": {
        backgroundColor: c.tooltipBackground,
        color: c.tooltipForeground,
      },
      ".cm-panels.cm-panels-top": {
        borderBottom: `1px solid ${c.gutterBorder}`,
      },
      ".cm-panel.cm-search": {
        display: "flex",
        flexWrap: "wrap",
        alignItems: "center",
        gap: "4px 6px",
        padding: "6px 32px 6px 10px",
        fontSize: "12px",
      },
      ".cm-panel.cm-search br": { flexBasis: "100%", height: "0" },
      ".cm-panel.cm-search label": {
        display: "inline-flex",
        alignItems: "center",
        gap: "4px",
        fontSize: "12px",
        color: c.completionDetail,
      },
      ".cm-panel.cm-search input[type=checkbox]": {
        accentColor: c.caret,
        margin: "0",
      },
      ".cm-panel.cm-search .cm-textfield": {
        height: "26px",
        minWidth: "12em",
        margin: "0",
        padding: "0 8px",
        fontFamily: monoFont,
        fontSize: "12px",
        color: c.foreground,
        backgroundColor: c.background,
        border: `1px solid ${c.tooltipBorder}`,
        borderRadius: "6px",
        outline: "none",
      },
      ".cm-panel.cm-search .cm-textfield:focus-visible": {
        borderColor: c.caret,
        boxShadow: `0 0 0 2px ${c.selection}`,
      },
      ".cm-panel.cm-search .cm-button": {
        height: "26px",
        margin: "0",
        padding: "0 10px",
        fontSize: "12px",
        textTransform: "capitalize",
        color: c.tooltipForeground,
        backgroundImage: "none",
        backgroundColor: c.background,
        border: `1px solid ${c.tooltipBorder}`,
        borderRadius: "6px",
        cursor: "pointer",
      },
      ".cm-panel.cm-search .cm-button:hover": {
        backgroundColor: c.completionSelected,
        color: c.completionSelectedForeground,
      },
      ".cm-panel.cm-search .cm-button:focus-visible, .cm-panel.cm-search [name=close]:focus-visible":
        {
          outline: `2px solid ${c.caret}`,
          outlineOffset: "1px",
        },
      ".cm-panel.cm-search [name=close]": {
        top: "50%",
        right: "8px",
        transform: "translateY(-50%)",
        width: "22px",
        height: "22px",
        fontSize: "16px",
        lineHeight: "1",
        color: c.completionDetail,
        borderRadius: "4px",
        cursor: "pointer",
      },
      ".cm-searchMatch": {
        backgroundColor: c.searchMatch,
        outline: "1px solid rgba(234, 179, 8, 0.6)",
        borderRadius: "2px",
      },
      ".cm-searchMatch.cm-searchMatch-selected": {
        backgroundColor: c.searchMatchSelected,
      },
      ".cm-selectionMatch": { backgroundColor: c.matchingBracket },
    },
    { dark },
  );
}

export const lightPalette: EditorPalette = {
  background: "#ffffff",
  foreground: "#0f172a",
  caret: "#2563eb",
  selection: "rgba(37, 99, 235, 0.12)",
  selectionFocused: "rgba(37, 99, 235, 0.18)",
  gutterForeground: "#64748b",
  gutterBorder: "#e2e8f0",
  activeLine: "rgba(148, 163, 184, 0.1)",
  activeLineGutterForeground: "#1d4ed8",
  activeLineGutterBackground: "#eff6ff",
  matchingBracket: "rgba(37, 99, 235, 0.14)",
  scrollbarThumb: "#cbd5e1",
  scrollbarThumbHover: "#94a3b8",
  tooltipBackground: "#ffffff",
  tooltipForeground: "#334155",
  tooltipBorder: "#e2e8f0",
  tooltipShadow:
    "0 0 0 1px rgba(2, 6, 23, 0.05), 0 10px 15px -3px rgba(0, 0, 0, 0.1), 0 4px 6px -4px rgba(0, 0, 0, 0.1)",
  completionSelected: "#eff6ff",
  completionSelectedForeground: "#1d4ed8",
  completionDetail: "#64748b",
  completionMatched: "#1d4ed8",
  searchMatch: "rgba(250, 204, 21, 0.25)",
  searchMatchSelected: "rgba(249, 115, 22, 0.12)",
  executedRail: "#2563eb",
};

export const darkPalette: EditorPalette = {
  background: "#020617",
  foreground: "#e2e8f0",
  caret: "#60a5fa",
  selection: "rgba(59, 130, 246, 0.2)",
  selectionFocused: "rgba(59, 130, 246, 0.28)",
  gutterForeground: "#8391a7",
  gutterBorder: "#1e293b",
  activeLine: "rgba(148, 163, 184, 0.08)",
  activeLineGutterForeground: "#93c5fd",
  activeLineGutterBackground: "rgba(59, 130, 246, 0.15)",
  matchingBracket: "rgba(96, 165, 250, 0.18)",
  scrollbarThumb: "#334155",
  scrollbarThumbHover: "#475569",
  tooltipBackground: "#0f172a",
  tooltipForeground: "#e2e8f0",
  tooltipBorder: "#334155",
  tooltipShadow:
    "0 0 0 1px rgba(255, 255, 255, 0.05), 0 10px 15px -3px rgba(0, 0, 0, 0.4), 0 4px 6px -4px rgba(0, 0, 0, 0.4)",
  completionSelected: "rgba(59, 130, 246, 0.15)",
  completionSelectedForeground: "#93c5fd",
  completionDetail: "#94a3b8",
  completionMatched: "#93c5fd",
  searchMatch: "rgba(250, 204, 21, 0.12)",
  searchMatchSelected: "rgba(249, 115, 22, 0.14)",
  executedRail: "#60a5fa",
};

// The editor paints with CSS variables set per theme on the root element, so
// it follows the .dark class the moment it changes, however it is changed.
function cssVar(prefix: string, key: string): string {
  return `--cm-${prefix}${key.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)}`;
}

function varsOf<T extends object>(prefix: string, values: T): T {
  return Object.fromEntries(
    Object.keys(values).map((k) => [k, `var(${cssVar(prefix, k)})`]),
  ) as T;
}

function declarations(prefix: string, values: object): string {
  return Object.entries(values)
    .map(([k, v]) => `${cssVar(prefix, k)}: ${v};`)
    .join(" ");
}

export function themeVariablesCss(): string {
  const light = `${declarations("", lightPalette)} ${declarations("tok-", lightTokens)}`;
  const dark = `${declarations("", darkPalette)} ${declarations("tok-", darkTokens)}`;
  return `:root { ${light} }\n:root.dark { ${dark} }`;
}

const THEME_STYLE_ID = "shellcn-codemirror-theme";

function installThemeVariables(): void {
  if (typeof document === "undefined") return;
  if (document.getElementById(THEME_STYLE_ID)) return;
  const style = document.createElement("style");
  style.id = THEME_STYLE_ID;
  style.textContent = themeVariablesCss();
  document.head.append(style);
}
installThemeVariables();

const themedPalette = varsOf("", lightPalette);
const themedHighlight = buildHighlight(varsOf("tok-", lightTokens));
const lightTheme = editorTheme(themedPalette, false);
const darkTheme = editorTheme(themedPalette, true);

function isDark(): boolean {
  return document.documentElement.classList.contains("dark");
}

// Colors follow the root's .dark class on their own; the theme is still
// swapped on a toggle so CodeMirror's own light/dark defaults match.
export function currentCodeMirrorTheme(): Extension {
  return [isDark() ? darkTheme : lightTheme, themedHighlight];
}

// Dialects lex dollar quotes, backticks and `::` casts correctly.
const SQL_DIALECTS: Record<string, SQLDialect> = {
  postgres: PostgreSQL,
  postgresql: PostgreSQL,
  mysql: MySQL,
  mariadb: MariaSQL,
  sqlite: SQLite,
  mssql: MSSQL,
  oracle: PLSQL,
  cql: Cassandra,
};

export function languageExtension(language?: string): Extension {
  const normalized = (language ?? "plaintext").toLowerCase().trim();
  switch (normalized) {
    case "json":
    case "jsonc":
    case "jsonl":
      return json();
    case "yaml":
    case "yml":
      return yaml();
    case "javascript":
    case "js":
    case "mongosh":
      return javascript();
    case "postgres":
    case "postgresql":
    case "mysql":
    case "mariadb":
    case "sqlite":
    case "mssql":
    case "oracle":
    case "cql":
      return sql({ dialect: SQL_DIALECTS[normalized] });
    case "sql":
    case "cypher":
    case "promql":
    case "metricsql":
      return sql();
    case "shell":
    case "sh":
    case "bash":
    case "zsh":
    case "fish":
      return StreamLanguage.define(shell);
    case "powershell":
    case "ps1":
      return StreamLanguage.define(powerShell);
    case "dockerfile":
    case "docker":
      return StreamLanguage.define(dockerFile);
    case "nginx":
      return StreamLanguage.define(nginx);
    case "toml":
      return StreamLanguage.define(toml);
    case "ini":
    case "conf":
    case "config":
    case "env":
    case "properties":
    case "editorconfig":
    case "gitignore":
    case "service":
    case "socket":
    case "timer":
      return StreamLanguage.define(properties);
    case "xml":
    case "html":
    case "svg":
      return StreamLanguage.define(xml);
    case "http":
      return StreamLanguage.define(http);
    default:
      return [];
  }
}

export function readOnlyExtension(readOnly: boolean): Extension {
  return [
    EditorState.readOnly.of(readOnly),
    EditorView.editable.of(!readOnly),
    readOnly ? EditorView.contentAttributes.of({ tabindex: "0" }) : [],
  ];
}

const SQL_LANGUAGES = new Set([
  "sql",
  "postgres",
  "postgresql",
  "mysql",
  "mariadb",
  "sqlite",
  "mssql",
  "oracle",
  "cql",
]);

function editorCompletions(
  catalog: CompletionCatalog | undefined,
  language: string | undefined,
): Extension {
  const normalized = (language ?? "").toLowerCase();
  const isSql = SQL_LANGUAGES.has(normalized);
  if (!catalog?.items.length && !isSql) return [];
  return completionExtension({
    catalog: catalog ?? { items: [] },
    dialect: SQL_DIALECTS[normalized],
    sql: isSql,
    loadColumns: catalog?.loadColumns,
  });
}

const SVG_NS = "http://www.w3.org/2000/svg";

// An SVG chevron: the default ⌄/› characters are missing from common
// monospace fonts and render as a fallback box.
export function foldMarker(open: boolean): HTMLElement {
  const label = open ? "Fold line" : "Unfold line";
  const span = document.createElement("span");
  span.className = "cm-shellcn-fold-marker";
  span.setAttribute("role", "img");
  span.setAttribute("aria-label", label);
  span.title = label;
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("width", "12");
  svg.setAttribute("height", "12");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2.5");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  const path = document.createElementNS(SVG_NS, "path");
  path.setAttribute("d", open ? "m6 9 6 6 6-6" : "m9 18 6-6-6-6");
  svg.append(path);
  span.append(svg);
  return span;
}

const foldMarkers = () => foldGutter({ markerDOM: foldMarker });

const foldMarkerTheme = EditorView.baseTheme({
  ".cm-shellcn-fold-marker": {
    display: "inline-flex",
    alignItems: "center",
    height: "100%",
    cursor: "pointer",
  },
});

const authoringSetup: Extension = [
  EditorState.allowMultipleSelections.of(true),
  rectangularSelection(),
  crosshairCursor(),
  closeBrackets(),
  foldMarkers(),
  foldMarkerTheme,
  lintGutter(),
  keymap.of([...closeBracketsKeymap, ...foldKeymap, indentWithTab]),
];

export function createCodeMirrorEditor(
  parent: HTMLElement,
  options: CodeMirrorOptions,
): CodeMirrorEditor {
  const language = new Compartment();
  const readOnly = new Compartment();
  const theme = new Compartment();
  const completions = new Compartment();
  const keymapMode = new Compartment();
  const changes = options.onChange ? changeReporter(options.onChange) : null;
  const state = EditorState.create({
    doc: options.value,
    extensions: [
      keymapMode.of([]),
      editorKeymapSync(keymapMode),
      editorSetup,
      EditorView.lineWrapping,
      EditorView.contentAttributes.of({
        "aria-label": options.ariaLabel ?? "Code editor",
      }),
      options.onDocChanged
        ? EditorView.updateListener.of((update) => {
            if (update.docChanged) options.onDocChanged?.();
          })
        : [],
      changes?.extension ?? [],
      options.authoring ? authoringSetup : [],
      options.folding && !options.authoring
        ? [foldMarkers(), foldMarkerTheme, keymap.of(foldKeymap)]
        : [],
      language.of(languageExtension(options.language)),
      readOnly.of(readOnlyExtension(options.readOnly === true)),
      theme.of(currentCodeMirrorTheme()),
      completions.of(editorCompletions(options.completions, options.language)),
      marksField,
      marksTheme,
      options.keys?.length ? Prec.highest(keymap.of(options.keys)) : [],
      options.onSelectionChange
        ? EditorView.updateListener.of((update) => {
            if (update.selectionSet) options.onSelectionChange?.();
          })
        : [],
    ],
  });
  const view = new EditorView({ state, parent });
  return {
    view,
    keymapMode,
    language,
    readOnly,
    theme,
    completions,
    flushChange: () => changes?.flush(),
  };
}

function diffCollapse(
  collapse?: boolean,
): { margin?: number; minSize?: number } | undefined {
  return collapse ? { margin: 3, minSize: 8 } : undefined;
}

function diffEditorExtensions(
  language: string | undefined,
  theme: Compartment,
  ariaLabel: string,
): Extension[] {
  return [
    editorSetup,
    EditorView.lineWrapping,
    EditorView.contentAttributes.of({ "aria-label": ariaLabel }),
    languageExtension(language),
    readOnlyExtension(true),
    theme.of(currentCodeMirrorTheme()),
  ];
}

export function createCodeMirrorDiffView(
  parent: HTMLElement,
  options: CodeMirrorDiffOptions,
): CodeMirrorDiffView {
  if (options.mode === DiffMode.Unified) {
    const theme = new Compartment();
    const view = new EditorView({
      parent,
      state: EditorState.create({
        doc: options.modified,
        extensions: [
          ...diffEditorExtensions(options.language, theme, "Modified content"),
          unifiedMergeView({
            original: options.original,
            mergeControls: false,
            gutter: true,
            collapseUnchanged: diffCollapse(options.collapseUnchanged),
          }),
        ],
      }),
    });
    return {
      destroy: () => view.destroy(),
      syncTheme: () => {
        view.dispatch({
          effects: theme.reconfigure(currentCodeMirrorTheme()),
        });
      },
    };
  }

  const originalTheme = new Compartment();
  const modifiedTheme = new Compartment();
  const view = new MergeView({
    a: {
      doc: options.original,
      extensions: diffEditorExtensions(
        options.language,
        originalTheme,
        "Original content",
      ),
    },
    b: {
      doc: options.modified,
      extensions: diffEditorExtensions(
        options.language,
        modifiedTheme,
        "Modified content",
      ),
    },
    parent,
    gutter: true,
    collapseUnchanged: diffCollapse(options.collapseUnchanged),
  });
  return {
    destroy: () => view.destroy(),
    syncTheme: () => {
      view.a.dispatch({
        effects: originalTheme.reconfigure(currentCodeMirrorTheme()),
      });
      view.b.dispatch({
        effects: modifiedTheme.reconfigure(currentCodeMirrorTheme()),
      });
    },
  };
}

export function editorValue(editor: CodeMirrorEditor | null): string {
  if (!editor) return "";
  editor.flushChange();
  return docText(editor.view.state.doc);
}

export function setEditorValue(
  editor: CodeMirrorEditor | null,
  value: string,
): void {
  if (!editor || docText(editor.view.state.doc) === value) return;
  editor.view.dispatch({
    changes: { from: 0, to: editor.view.state.doc.length, insert: value },
  });
}

export function setEditorLanguage(
  editor: CodeMirrorEditor | null,
  language: string | undefined,
): void {
  editor?.view.dispatch({
    effects: editor.language.reconfigure(languageExtension(language)),
  });
}

export function setEditorReadOnly(
  editor: CodeMirrorEditor | null,
  readOnly: boolean,
): void {
  editor?.view.dispatch({
    effects: editor.readOnly.reconfigure(readOnlyExtension(readOnly)),
  });
}

export function syncCodeMirrorTheme(editor: CodeMirrorEditor | null): void {
  editor?.view.dispatch({
    effects: editor.theme.reconfigure(currentCodeMirrorTheme()),
  });
}

export function setEditorCompletions(
  editor: CodeMirrorEditor | null,
  catalog: CompletionCatalog,
  language?: string,
): void {
  editor?.view.dispatch({
    effects: editor.completions.reconfigure(
      editorCompletions(catalog, language),
    ),
  });
}

function diagnosticsOf(marks: EditorMark[], length: number): Diagnostic[] {
  return marks
    .filter((m) => m.kind === "error" && m.message)
    .map((m) => {
      const from = Math.max(0, Math.min(m.from, length));
      return {
        from,
        to: Math.max(from, Math.min(m.to, length)),
        severity: "error",
        message: m.message!,
        markClass: "cm-shellcn-error-mark",
      };
    });
}

export function setEditorMarks(
  editor: CodeMirrorEditor | null,
  marks: EditorMark[],
): void {
  if (!editor) return;
  const { state } = editor.view;
  const diagnostics = diagnosticsOf(marks, state.doc.length);
  editor.view.dispatch(setDiagnostics(state, diagnostics), {
    effects: setMarksEffect.of(marks),
  });
}

export function openEditorSearch(editor: CodeMirrorEditor | null): void {
  if (!editor) return;
  openSearchPanel(editor.view);
}

// The main selection, or the empty cursor position when nothing is selected.
export function editorSelection(editor: CodeMirrorEditor | null): {
  from: number;
  to: number;
} {
  const range = editor?.view.state.selection.main;
  return { from: range?.from ?? 0, to: range?.to ?? 0 };
}

export function focusEditorAt(
  editor: CodeMirrorEditor | null,
  pos: number,
): void {
  if (!editor) return;
  const at = Math.max(0, Math.min(pos, editor.view.state.doc.length));
  editor.view.dispatch({
    selection: { anchor: at },
    effects: EditorView.scrollIntoView(at, { y: "center" }),
  });
  editor.view.focus();
}
