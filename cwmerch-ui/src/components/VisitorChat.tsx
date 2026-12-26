import { type FormEvent, type KeyboardEvent as ReactKeyboardEvent, useEffect, useRef, useState } from "react";
import { FiMessageCircle, FiSend, FiTrash2, FiX } from "react-icons/fi";
import { api } from "../api/client";
import { useI18n } from "../i18n/I18nContext";
import Markdown from "./Markdown";
import ErrorConsole, { aiErrorText, aiReproduceText } from "./ErrorConsole";

// VisitorChat is the storefront chatbot (an option the administrators turn on):
// a floating button opening a chat with the shop's assistant, which answers
// from the public catalogue. The conversation is kept in this tab only
// (sessionStorage) and sent with each question; the API rate limits visitors.
const STORE_KEY = "cwmerch.visitorChat";
const MAX_LEN = 1000;

const load = () => {
  try {
    const v = JSON.parse(sessionStorage.getItem(STORE_KEY) || "[]");
    return Array.isArray(v) ? v : [];
  } catch {
    return [];
  }
};

const VisitorChat = ({ config, raised }: { config: { enabled?: boolean; title?: string; welcome?: string }; raised: boolean }) => {
  const { t, errMsg, locale } = useI18n();
  const [open, setOpen] = useState(false);
  const [messages, setMessages] = useState(load);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [detail, setDetail] = useState("");
  const [reproduce, setReproduce] = useState("");
  const listRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    try {
      sessionStorage.setItem(STORE_KEY, JSON.stringify(messages.slice(-20)));
    } catch {
      /* storage unavailable: the chat lasts until the page is left */
    }
  }, [messages]);

  useEffect(() => {
    if (open) {
      listRef.current?.scrollTo({ top: listRef.current.scrollHeight });
      inputRef.current?.focus();
    }
  }, [open, messages, busy]);

  useEffect(() => {
    if (!open) return undefined;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open]);

  const title = config.title || t("visitorChat.title");
  const send = async (e: FormEvent | ReactKeyboardEvent<HTMLTextAreaElement>) => {
    e.preventDefault();
    const text = draft.trim();
    if (!text || busy) return;
    const next = [...messages, { role: "user", message: text }];
    setMessages(next);
    setDraft("");
    setNotice("");
    setDetail("");
    setReproduce("");
    setBusy(true);
    try {
      const { data } = await api.post<{ status: string; message: string }>("/v1/shop/chat", { messages: next.slice(-10) }, { params: { lng: locale } });
      setMessages((m) => [...m, { role: "assistant", message: data.message || "" }]);
    } catch (err) {
      const status = err?.response?.status;
      if (status === 429) {
        const secs = Number(err.response.data?.retryAfter) || 600;
        setNotice(t("visitorChat.rateLimited", { minutes: Math.max(1, Math.ceil(secs / 60)) }));
      } else {
        setNotice(errMsg(err));
        setDetail(aiErrorText(err)); // only given to signed-in shop managers
        setReproduce(aiReproduceText(err)); // idem
      }
      // the question wasn't answered: give it back to edit or resend later
      setMessages((m) => m.slice(0, -1));
      setDraft(text);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      {open && (
        <section className={`visitor-chat ${raised ? "is-raised" : ""}`} role="dialog" aria-label={title}>
          <header className="visitor-chat-head">
            <strong>{title}</strong>
            <div className="row">
              {messages.length > 0 && (
                <button type="button" className="icon-btn" onClick={() => setMessages([])} aria-label={t("visitorChat.clear")} title={t("visitorChat.clear")}>
                  <FiTrash2 />
                </button>
              )}
              <button type="button" className="icon-btn" onClick={() => setOpen(false)} aria-label={t("common.close")} title={t("common.close")}>
                <FiX />
              </button>
            </div>
          </header>
          <div className="visitor-chat-list" ref={listRef} aria-live="polite">
            <div className="visitor-chat-msg is-assistant">
              <Markdown>{config.welcome || t("visitorChat.welcome")}</Markdown>
            </div>
            {messages.map((m, i) => (
              <div key={i} className={`visitor-chat-msg ${m.role === "user" ? "is-user" : "is-assistant"}`}>
                {m.role === "user" ? <p>{m.message}</p> : <Markdown>{m.message}</Markdown>}
              </div>
            ))}
            {busy && (
              <div className="visitor-chat-msg is-assistant is-typing" aria-label={t("visitorChat.thinking")}>
                <span />
                <span />
                <span />
              </div>
            )}
          </div>
          {notice && <p className="visitor-chat-notice">{notice}</p>}
          {detail && (
            <div className="visitor-chat-console">
              <ErrorConsole text={detail} />
              <ErrorConsole text={reproduce} title={t("errorConsole.reproduce")} defaultOpen={false} />
            </div>
          )}
          <form className="visitor-chat-form" onSubmit={send}>
            <label className="sr-only" htmlFor="visitor-chat-input">
              {t("visitorChat.placeholder")}
            </label>
            <textarea
              id="visitor-chat-input"
              ref={inputRef}
              rows={1}
              maxLength={MAX_LEN}
              value={draft}
              placeholder={t("visitorChat.placeholder")}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey) send(e);
              }}
            />
            <button type="submit" className="btn btn-primary btn-sm" disabled={busy || !draft.trim()} aria-label={t("visitorChat.send")}>
              <FiSend />
            </button>
          </form>
          <p className="visitor-chat-foot">{t("visitorChat.disclaimer")}</p>
        </section>
      )}
      <button
        type="button"
        className={`visitor-chat-fab ${raised ? "is-raised" : ""}`}
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        aria-label={open ? t("common.close") : title}
        title={title}
      >
        {open ? <FiX /> : <FiMessageCircle />}
      </button>
    </>
  );
};

export default VisitorChat;
