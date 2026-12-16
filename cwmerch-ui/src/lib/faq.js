// A page's FAQ block (see the API's woo/faq.go): plain HTML that WordPress
// shows too —
//   <div class="cwmerch-faq">
//     <details class="cwmerch-faq-item" open>
//       <summary class="cwmerch-faq-question">Question</summary>
//       <div class="cwmerch-faq-answer"><p>Answer</p></div>
//     </details>
//   </div>
// splitFaq cuts a page's HTML around its block (a top-level element), so the
// FAQ editor edits the questions and the content editor the text around.

const escapeHtml = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

const html = (nodes) =>
  nodes
    .map((n) => (n.nodeType === 1 ? n.outerHTML : n.nodeType === 3 ? escapeHtml(n.textContent) : ""))
    .join("")
    .trim();

// splitFaq: { before, items, after } when the page has a FAQ block at its top
// level, else null.
export const splitFaq = (content) => {
  if (!content || !content.includes("cwmerch-faq")) return null;
  const doc = new DOMParser().parseFromString(`<div id="root">${content}</div>`, "text/html");
  const root = doc.getElementById("root");
  const nodes = [...root.childNodes];
  const at = nodes.findIndex((n) => n.nodeType === 1 && n.classList.contains("cwmerch-faq"));
  if (at < 0) return null;
  const items = [...nodes[at].querySelectorAll("details")]
    .filter((d) => !d.parentElement.closest("details"))
    .map((d) => {
      const summary = [...d.children].find((c) => c.tagName === "SUMMARY");
      const wrap = [...d.children].find((c) => c.classList.contains("cwmerch-faq-answer"));
      const rest = wrap ? wrap.innerHTML : html([...d.childNodes].filter((c) => c !== summary));
      return { question: (summary?.textContent || "").replace(/\s+/g, " ").trim(), answer: rest.trim(), open: d.hasAttribute("open") };
    });
  return { before: html(nodes.slice(0, at)), items, after: html(nodes.slice(at + 1)) };
};

// faqHtml writes the questions as the page's FAQ block.
export const faqHtml = (items) =>
  `<div class="cwmerch-faq">\n${items
    .filter((it) => it.question.trim())
    .map(
      (it) =>
        `<details class="cwmerch-faq-item"${it.open ? " open" : ""}><summary class="cwmerch-faq-question">${escapeHtml(it.question.trim())}</summary><div class="cwmerch-faq-answer">${(it.answer || "").trim()}</div></details>`
    )
    .join("\n")}\n</div>`;

// joinFaq puts the page back together.
export const joinFaq = ({ before, items, after }) => [before, faqHtml(items), after].filter((x) => x && x.trim()).join("\n");
