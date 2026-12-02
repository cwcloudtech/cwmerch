import { lazy, Suspense } from "react";
import { FiCode } from "react-icons/fi";

// CodeEditor is a code editor with syntax highlighting (Monaco, as in
// comwork-cloud-ui), loaded on demand: the storefront never downloads it.
// While it loads, the value stays editable in a plain text area.
const MonacoEditor = lazy(() => import("./MonacoEditor"));

const LABELS = { gomarkdown: "MARKDOWN + GO TEMPLATE" };

const CodeEditor = ({ value, onChange, language = "css", height = "320px", label, hint }) => (
  <div className="code-editor">
    <div className="code-editor-bar">
      <FiCode aria-hidden="true" /> <span>{label}</span> <span className="code-editor-lang">{LABELS[language] || language.toUpperCase()}</span>
    </div>
    <Suspense
      fallback={
        <textarea
          className="input mono-area code-editor-fallback"
          style={{ height }}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          spellCheck={false}
          dir="ltr"
          aria-label={label}
        />
      }
    >
      <MonacoEditor value={value} onChange={onChange} language={language} height={height} label={label} />
    </Suspense>
    {hint && <p className="hint">{hint}</p>}
  </div>
);

export default CodeEditor;
