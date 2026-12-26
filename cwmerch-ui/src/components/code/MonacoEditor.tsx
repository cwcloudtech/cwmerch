import Editor, { loader } from "@monaco-editor/react";
import * as monaco from "monaco-editor";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";
import CssWorker from "monaco-editor/language/css/css.worker?worker";
import HtmlWorker from "monaco-editor/language/html/html.worker?worker";

// Monaco (the editor of comwork-cloud-ui), bundled with the back office rather
// than loaded from a CDN: a self-hosted shop calls no third party. Only the
// CSS and HTML language workers are wired (the others fall back to the plain
// editor one).
self.MonacoEnvironment = {
  getWorker(_, label) {
    if (label === "html") return new HtmlWorker();
    return label === "css" || label === "scss" || label === "less" ? new CssWorker() : new EditorWorker();
  },
};
loader.config({ monaco });

// "gomarkdown": the documents' template, Markdown with Go template actions.
const GO_WORDS = ["if", "else", "end", "range", "with", "define", "template", "block", "break", "continue", "nil", "true", "false"];
const GO_FUNCS = ["and", "or", "not", "eq", "ne", "lt", "le", "gt", "ge", "len", "index", "slice", "printf", "print", "println", "html", "urlquery", "upper", "lower", "join"];
monaco.languages.register({ id: "gomarkdown" });
monaco.languages.setLanguageConfiguration("gomarkdown", {
  comments: { blockComment: ["{{/*", "*/}}"] },
  brackets: [["{{", "}}"], ["[", "]"], ["(", ")"]],
  autoClosingPairs: [
    { open: "{{", close: "}}" },
    { open: "[", close: "]" },
    { open: "(", close: ")" },
    { open: '"', close: '"' },
  ],
});
monaco.languages.setMonarchTokensProvider("gomarkdown", {
  words: GO_WORDS,
  funcs: GO_FUNCS,
  tokenizer: {
    root: [
      [/\{\{-?\s*\/\*/, "comment", "@comment"],
      [/\{\{-?/, { token: "delimiter.bracket", next: "@action" }],
      [/^\s*\|?(?:\s*:?-{3,}:?\s*\|?)+\s*$/, "comment"],
      [/^#{1,6}\s/, "keyword"],
      [/^\s*[-*]\s/, "keyword"],
      [/\*\*/, "strong"],
      [/\|/, "comment"],
      [/!\[/, "string.link"],
      [/\]\(|\)/, "string.link"],
    ],
    comment: [
      [/\*\/\s*-?\}\}/, "comment", "@pop"],
      [/./, "comment"],
    ],
    action: [
      [/-?\}\}/, { token: "delimiter.bracket", next: "@pop" }],
      [/"(?:[^"\\]|\\.)*"|`[^`]*`/, "string"],
      [/\$?(?:\.[A-Za-z_]\w*)+/, "variable"],
      [/\$\w*/, "variable"],
      [/-?\d+(?:\.\d+)?/, "number"],
      [/[A-Za-z_]\w*/, { cases: { "@words": "keyword", "@funcs": "type", "@default": "identifier" } }],
      [/:=|=|\|/, "operator"],
    ],
  },
});

interface MonacoEditorProps {
  value: string;
  onChange: (value: string) => void;
  language?: string;
  height?: string;
  readOnly?: boolean;
  label: string;
}

const MonacoEditor = ({ value, onChange, language = "css", height = "320px", readOnly = false, label }: MonacoEditorProps) => (
  <Editor
    height={height}
    theme="vs-dark"
    language={language}
    value={value}
    onChange={(v) => onChange?.(v ?? "")}
    options={{
      readOnly,
      minimap: { enabled: false },
      fontSize: 13,
      scrollBeyondLastLine: false,
      wordWrap: "on",
      tabSize: 2,
      automaticLayout: true,
      ariaLabel: label,
    }}
  />
);

export default MonacoEditor;
