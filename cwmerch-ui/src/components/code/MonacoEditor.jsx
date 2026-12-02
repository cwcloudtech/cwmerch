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

const MonacoEditor = ({ value, onChange, language = "css", height = "320px", readOnly = false, label }) => (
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
