import { type FormEvent, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiActivity, FiArrowDown, FiArrowUp, FiEdit2, FiExternalLink, FiPlus, FiSave, FiShare2, FiStar, FiTrash2, FiX } from "react-icons/fi";
import { api, cwcloudSignupUrl } from "../../api/client";
import { useAuth } from "../../context/AuthContext";
import { useI18n } from "../../i18n/I18nContext";
import { type Ai, searchShareable } from "./useAi";
import { ConfirmModal, ErrorBox, Field, Modal, TextArea, TextField, Toggle } from "../../components/ui";
import { Select } from "../../components/Select";
import ErrorConsole from "../../components/ErrorConsole";
import HeadersEditor, { type HeaderDraft } from "./HeadersEditor";
import { failureText, reproduceText, saveFailureText } from "./connectionTest";
import type { AIConnection, AIConnectionACL, AiConnectionPayload, AiShareableContact, AiTestResponse, VisitorChatAdmin, VisitorChatSettings } from "../../api/types";

type ConnectionForm = Omit<Required<AiConnectionPayload>, "maxTokens" | "headers"> & { maxTokens: number | string; headers: HeaderDraft[] };

const emptyForm: ConnectionForm = {
  provider: "",
  name: "",
  token: "",
  model: "",
  baseUrl: "",
  maxTokens: "",
  standard: "openai",
  tokenUrl: "",
  clientId: "",
  keyId: "",
  p12Password: "",
  scopes: "",
  headers: [],
};

// hasAdvancedOIDC: a stored optional OIDC setting the "Advanced configuration"
// panel must not hide by surprise.
const hasAdvancedOIDC = (c: Partial<AIConnection>) => !!(c && ((c.standard && c.standard !== "openai") || c.tokenUrl || c.clientId || c.keyId || c.scopes || c.hasP12Password));

// The provider whose key is OIDC credentials (client credentials + private_key_jwt)
// and whose gateway speaks the OpenAI or the Anthropic standard.
export const OIDC_PROVIDER = "litellm-oidc-pkjwt";

// The same gateway without the OIDC authentication: an optional API key sent as
// a Bearer, the standard choice, a required base URL and model.
export const LITELLM_PROVIDER = "litellm";

const decodeBase64 = (value: string) => {
  const s = value.replace(/\s+/g, "").replace(/=+$/, "");
  if (!s || !/^[A-Za-z0-9+/]+$/.test(s)) return null;
  try {
    return window.atob(s + "=".repeat((4 - (s.length % 4)) % 4));
  } catch {
    return null;
  }
};

const isJSONObject = (value: string) => {
  const v = (value || "").trim();
  if (!v.startsWith("{")) return false;
  try {
    return typeof JSON.parse(v) === "object";
  } catch {
    return false;
  }
};

// detectCredentials mirrors the API's detection: a credentials JSON (plain or
// base64), a PEM private key (plain or base64), a PKCS#12 bundle in base64 (an
// ASN.1 SEQUENCE, possibly base64 twice); "" when empty, "invalid" otherwise.
export const detectCredentials = (raw: string) => {
  const value = (raw || "").trim();
  if (!value) return "";
  if (isJSONObject(value)) return "json";
  const decoded = decodeBase64(value);
  if (decoded !== null && isJSONObject(decoded)) return "json";
  if (value.includes("-----BEGIN ") || (decoded || "").includes("-----BEGIN ")) return "pem";
  if (decoded && decoded.charCodeAt(0) === 0x30) return "p12";
  const inner = decoded ? decodeBase64(decoded) : null;
  if (inner && inner.charCodeAt(0) === 0x30) return "p12";
  return "invalid";
};

const randomSuffix = () => {
  const bytes = new Uint8Array(4);
  window.crypto?.getRandomValues?.(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
};

// Opens the CWCloud console signup (CWCLOUD_CONSOLE_URL) in a new tab.
export const CwcloudSignupLink = ({ small = true }: { small?: boolean }) => {
  const { t } = useI18n();
  return (
    <a className={`btn btn-secondary ${small ? "btn-sm" : ""}`} href={cwcloudSignupUrl()} target="_blank" rel="noreferrer">
      <FiExternalLink aria-hidden="true" /> {t("ai.createCwcloudAccount")}
    </a>
  );
};

const memberLabel = (s: AiShareableContact) => [s.name, s.surname].filter(Boolean).join(" ") || s.email;

// Subscriptions manages AI connections (ported from cwclock's AiSubscriptions):
// provider catalogue, CRUD, default (= first) + reorder, sharing by email.
// VisitorChatCard: the storefront chatbot option (administrators only), with
// the warning that every visitor question is paid in tokens.
const VisitorChatCard = () => {
  const { t, errMsg } = useI18n();
  const [s, setS] = useState<VisitorChatAdmin | false | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api
      .get<VisitorChatAdmin>("/v1/admin/ai/visitor-chat")
      .then(({ data }) => setS(data))
      .catch(() => setS(false));
  }, []);
  if (!s) return null;
  const save = async (patch: Partial<VisitorChatSettings>) => {
    setBusy(true);
    try {
      const { data } = await api.put<VisitorChatAdmin>("/v1/admin/ai/visitor-chat", { enabled: s.enabled, title: s.title, welcome: s.welcome, ...patch });
      setS(data);
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  const minutes = Math.max(1, Math.round((s.windowSeconds || 600) / 60));
  return (
    <section className="card stack visitor-chat-admin">
      <div className="row-between">
        <h2>{t("visitorChat.adminTitle")}</h2>
        <Toggle checked={!!s.enabled} onChange={(enabled) => save({ enabled })} label={s.enabled ? t("common.on") : t("common.off")} disabled={busy} />
      </div>
      <p className="muted">{t("visitorChat.adminIntro")}</p>
      <p className="notice notice-warning">{t("visitorChat.costWarning", { n: s.maxPrompts || 1, minutes })}</p>
      {s.subscription ? (
        <p className="small">
          {t("visitorChat.usesSubscription", { name: s.subscription.name || s.subscription.provider, model: s.subscription.model || s.subscription.provider })}
        </p>
      ) : (
        <p className="notice">{t("visitorChat.noSubscription")}</p>
      )}
      <div className="form-grid">
        <TextField label={t("visitorChat.titleLabel")} value={s.title || ""} onChange={(title) => setS({ ...s, title })} placeholder={t("visitorChat.title")} />
        <TextField label={t("visitorChat.welcomeLabel")} value={s.welcome || ""} onChange={(welcome) => setS({ ...s, welcome })} placeholder={t("visitorChat.welcome")} />
      </div>
      <div>
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => save({})} disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </section>
  );
};

const Subscriptions = ({ ai }: { ai: Ai }) => {
  const { t, errMsg } = useI18n();
  const { user, isAdmin } = useAuth();
  const { providers, connections } = ai;
  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState<null | AIConnection>(null);
  const [form, setForm] = useState<ConnectionForm>(emptyForm);
  const [suffix, setSuffix] = useState(randomSuffix);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [headersOpen, setHeadersOpen] = useState(false);
  const [testing, setTesting] = useState(false);
  // failure: the troubleshooting console of a failed test or save; reproduce:
  // the request the last test sent (curl + raw).
  const [failure, setFailure] = useState("");
  const [reproduce, setReproduce] = useState("");
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [deleting, setDeleting] = useState<AIConnection | null>(null);
  const [sharing, setSharing] = useState<null | AIConnection>(null);
  const [shares, setShares] = useState<AIConnectionACL[]>([]);
  const [shareEmail, setShareEmail] = useState("");
  const [suggestions, setSuggestions] = useState<AiShareableContact[]>([]);

  useEffect(() => {
    if (!sharing) return undefined;
    const term = shareEmail.trim();
    if (term.length < 2) {
      setSuggestions([]);
      return undefined;
    }
    let cancelled = false;
    const handle = setTimeout(async () => {
      const r = await searchShareable(term);
      if (!cancelled) setSuggestions(r);
    }, 300);
    return () => {
      cancelled = true;
      clearTimeout(handle);
    };
  }, [shareEmail, sharing]);

  const selected = providers.find((p) => p.name === form.provider);
  const effectiveModel = form.model.trim() || selected?.defaultModel || "";
  const suggestedName = effectiveModel ? `${effectiveModel}-${suffix}` : "";
  const set = (k: string) => (v: any) => setForm((f) => ({ ...f, [k]: v }));
  const owned = (c: AIConnection) => c.ownerId === user?.id || c.role === "owner";
  const isOIDC = form.provider === OIDC_PROVIDER;
  const isLiteLLM = form.provider === LITELLM_PROVIDER;
  const detected = isOIDC ? detectCredentials(form.token) : "";

  const openAdd = () => {
    setEditing(null);
    setForm(emptyForm);
    setSuffix(randomSuffix());
    setError(null);
    setFailure("");
    setReproduce("");
    setAdvancedOpen(false);
    setShowForm(true);
  };
  const openEdit = (c: AIConnection) => {
    setEditing(c);
    setForm({
      ...emptyForm,
      provider: c.provider || "",
      name: c.name || "",
      model: c.model || "",
      baseUrl: c.baseUrl || "",
      maxTokens: c.maxTokens ? String(c.maxTokens) : "",
      standard: c.standard || "openai",
      tokenUrl: c.tokenUrl || "",
      clientId: c.clientId || "",
      keyId: c.keyId || "",
      scopes: c.scopes || "",
      headers: (c.headers || []).map((h) => ({ name: h.name, value: "", hasValue: !!h.hasValue })),
    });
    setError(null);
    setFailure("");
    setReproduce("");
    setAdvancedOpen(c.provider === OIDC_PROVIDER && hasAdvancedOIDC(c));
    setShowForm(true);
  };

  // payload is the form as the API takes it (create, update and test); null
  // when the form can't be sent (the error is set).
  const payload = () => {
    if (!form.provider) return setError(t("ai.pickProviderError")), null;
    if (!editing && !isLiteLLM && !form.token.trim()) return setError(t(isOIDC ? "ai.oidc.credentialsRequired" : "ai.keyRequired")), null;
    if (isLiteLLM && !form.model.trim()) return setError(t("ai.litellm.modelRequired")), null;
    if (isOIDC && detected === "invalid") return setError(t("ai.oidc.detectedInvalid")), null;
    const p: AiConnectionPayload = {
      provider: form.provider,
      name: form.name.trim() || suggestedName,
      token: form.token.trim(),
      model: form.model.trim(),
      baseUrl: form.baseUrl.trim(),
      maxTokens: form.maxTokens ? Number(form.maxTokens) : 0,
      headers: form.headers.filter((h) => h.name.trim() || h.value).map((h) => ({ name: h.name.trim(), value: h.value || "" })),
    };
    if (isLiteLLM) p.standard = form.standard;
    if (isOIDC) {
      Object.assign(p, {
        standard: form.standard,
        tokenUrl: form.tokenUrl.trim(),
        clientId: form.clientId.trim(),
        keyId: form.keyId.trim(),
        p12Password: form.p12Password,
        scopes: form.scopes.trim(),
      });
    }
    return p;
  };

  // A refused OIDC setting may sit in the collapsed panel: show it.
  const revealRefused = (err: any) => {
    if (isOIDC && err?.response?.data?.i18n_code === "errors.aiInvalidCredentials") setAdvancedOpen(true);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setFailure("");
    const body = payload();
    if (!body) return;
    setBusy(true);
    try {
      if (editing) await ai.updateConnection(editing.id, body);
      else await ai.createConnection(body);
      setShowForm(false);
    } catch (err) {
      setError(errMsg(err));
      setFailure(saveFailureText(err, editing ? `PUT /v1/ai/connections/${editing.id}` : "POST /v1/ai/connections/"));
      revealRefused(err);
    } finally {
      setBusy(false);
    }
  };

  // testConnection sends the values of the form (unsaved, with the id when
  // editing: its stored secrets fill the blank ones) to POST /connections/test.
  const testConnection = async () => {
    setError(null);
    setFailure("");
    setReproduce("");
    const body = payload();
    if (!body) return;
    setTesting(true);
    try {
      const { data } = await api.post<AiTestResponse>("/v1/ai/connections/test", editing ? { ...body, id: editing.id } : body);
      setReproduce(reproduceText(data));
      if (data.ok) toast.success(t("ai.test.ok", { code: data.http_code ?? "?", ms: data.duration_ms ?? 0 }));
      else {
        setError(t("ai.test.failed"));
        setFailure(failureText(data));
      }
    } catch (err) {
      setError(errMsg(err));
      setFailure(saveFailureText(err, "POST /v1/ai/connections/test"));
      revealRefused(err);
    } finally {
      setTesting(false);
    }
  };

  const tryIt = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const move = (index: number, delta: number) => {
    const ids = connections.map((c) => c.id);
    const j = index + delta;
    if (j < 0 || j >= ids.length) return;
    [ids[index], ids[j]] = [ids[j], ids[index]];
    tryIt(() => ai.reorderConnections(ids));
  };
  const makeDefault = (c: AIConnection) => tryIt(() => ai.reorderConnections([c.id, ...connections.filter((x) => x.id !== c.id).map((x) => x.id)]));

  const openShares = async (c: AIConnection) => {
    setSharing(c);
    setShareEmail("");
    try {
      setShares(await ai.listShares(c.id));
    } catch {
      setShares([]);
    }
  };
  const addShare = (e: FormEvent) => {
    e.preventDefault();
    if (!sharing || !shareEmail.trim()) return;
    tryIt(async () => {
      const updated = await ai.share(sharing.id, shareEmail.trim());
      setShares(updated.length ? updated : await ai.listShares(sharing.id));
      setShareEmail("");
    });
  };
  const removeShare = (userId: string) =>
    tryIt(async () => {
      if (!sharing) return;
      await ai.unshare(sharing.id, userId);
      setShares((prev) => prev.filter((s) => s.userId !== userId));
    });

  return (
    <div className="stack">
      {isAdmin && <VisitorChatCard />}
      <div className="section-head">
        <h2>{t("ai.subscriptions")}</h2>
        <div className="row wrap">
          <CwcloudSignupLink />
          <button type="button" className="btn btn-primary btn-sm" onClick={openAdd}>
            <FiPlus aria-hidden="true" /> {t("ai.addSubscription")}
          </button>
        </div>
      </div>
      <p className="muted">{t("ai.intro")}</p>
      {connections.length === 0 ? (
        <p className="muted">{t("ai.noSubscriptions")}</p>
      ) : (
        <ul className="plain-list">
          {connections.map((c, i) => (
            <li key={c.id} className="list-row">
              <span>
                <strong>{c.name || c.provider}</strong> {i === 0 && <span className="badge badge-processing">{t("ai.default")}</span>}{" "}
                {!owned(c) && <span className="badge">{t("ai.shared")}</span>}
                <br />
                <span className="muted small">
                  {c.provider}
                  {c.model ? ` · ${c.model}` : ""}
                </span>
              </span>
              <span className="row-actions">
                <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                  <FiArrowUp />
                </button>
                <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={i === connections.length - 1} aria-label={t("common.moveDown")}>
                  <FiArrowDown />
                </button>
                {i !== 0 && (
                  <button type="button" className="icon-btn" onClick={() => makeDefault(c)} aria-label={t("ai.setDefault")} title={t("ai.setDefault")}>
                    <FiStar />
                  </button>
                )}
                {owned(c) && (
                  <>
                    <button type="button" className="icon-btn" onClick={() => openShares(c)} aria-label={t("ai.share")} title={t("ai.share")}>
                      <FiShare2 />
                    </button>
                    <button type="button" className="icon-btn" onClick={() => openEdit(c)} aria-label={t("common.edit")} title={t("common.edit")}>
                      <FiEdit2 />
                    </button>
                    <button type="button" className="icon-btn danger" onClick={() => setDeleting(c)} aria-label={t("common.delete")} title={t("common.delete")}>
                      <FiTrash2 />
                    </button>
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}

      <Modal show={showForm} title={editing ? t("ai.editSubscription") : t("ai.addSubscription")} onClose={() => !headersOpen && setShowForm(false)}>
        <form className="stack" onSubmit={submit}>
          <Field label={t("ai.provider")} required>
            {(id) => (
              <Select id={id} className="input" value={form.provider} onChange={(v) => set("provider")(v)} required>
                <option value="">{t("ai.pickProvider")}</option>
                {providers.map((p) => (
                  <option key={p.name} value={p.name}>
                    {p.label || p.name}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <div className="row">
            <CwcloudSignupLink />
          </div>
          <TextField label={t("ai.name")} value={form.name} onChange={set("name")} placeholder={suggestedName || t("ai.namePlaceholder")} />
          {isOIDC ? (
            <>
              <TextField label={t("ai.baseUrl")} value={form.baseUrl} onChange={set("baseUrl")} placeholder="https://litellm.example.com" hint={t("ai.oidc.baseUrlHint")} required />
              <TextArea
                label={t("ai.oidc.credentials")}
                rows={5}
                autoComplete="off"
                spellCheck={false}
                value={form.token}
                onChange={set("token")}
                placeholder={editing ? t("ai.oidc.credentialsLeaveBlank") : t("ai.oidc.credentialsPlaceholder")}
                hint={detected ? t(`ai.oidc.detected.${detected}`) : editing && editing.hasToken ? t("ai.oidc.credentialsStored") : t("ai.oidc.credentialsHint")}
                required={!editing}
              />
            </>
          ) : isLiteLLM ? (
            <>
              <TextField label={t("ai.baseUrl")} value={form.baseUrl} onChange={set("baseUrl")} placeholder="https://litellm.example.com" hint={t("ai.oidc.baseUrlHint")} required />
              <TextField
                label={t("ai.litellm.apiKey")}
                type="password"
                autoComplete="off"
                value={form.token}
                onChange={set("token")}
                placeholder={editing && editing.hasToken ? t("ai.keyLeaveBlank") : ""}
                hint={editing && editing.hasToken ? t("ai.litellm.apiKeyStored") : t("ai.litellm.apiKeyHint")}
              />
              <Field label={t("ai.oidc.standard")}>
                {(id) => (
                  <Select id={id} className="input" value={form.standard} onChange={(v) => set("standard")(v)}>
                    <option value="openai">OpenAI</option>
                    <option value="anthropic">Anthropic</option>
                  </Select>
                )}
              </Field>
            </>
          ) : (
            <TextField
              label={t("ai.apiKey")}
              type="password"
              autoComplete="off"
              value={form.token}
              onChange={set("token")}
              placeholder={editing ? t("ai.keyLeaveBlank") : selected?.keyHint || ""}
              required={!editing}
            />
          )}
          <Field label={t("ai.model")} required={isLiteLLM}>
            {(id) => (
              <>
                <input id={id} className="input" list="ai-models" required={isLiteLLM} value={form.model} onChange={(e) => set("model")(e.target.value)} placeholder={selected?.defaultModel || ""} />
                <datalist id="ai-models">
                  {(selected?.models || []).map((m) => (
                    <option key={m} value={m} />
                  ))}
                </datalist>
              </>
            )}
          </Field>
          {!isOIDC && !isLiteLLM && <TextField label={t("ai.baseUrl")} value={form.baseUrl} onChange={set("baseUrl")} placeholder={selected?.defaultUrl || "https://..."} />}
          {!isOIDC && <TextField label={t("ai.maxTokens")} type="number" min="1" value={form.maxTokens} onChange={set("maxTokens")} />}
          <HeadersEditor headers={form.headers} onChange={set("headers")} onModal={setHeadersOpen} />
          {isOIDC && (
            <details className="fieldset" open={advancedOpen} onToggle={(e) => setAdvancedOpen(e.currentTarget.open)}>
              <summary>{t("ai.oidc.advanced")}</summary>
              <div className="stack">
                <Field label={t("ai.oidc.standard")}>
                  {(id) => (
                    <Select id={id} className="input" value={form.standard} onChange={(v) => set("standard")(v)}>
                      <option value="openai">OpenAI</option>
                      <option value="anthropic">Anthropic</option>
                    </Select>
                  )}
                </Field>
                <TextField label={t("ai.oidc.tokenUrl")} type="url" value={form.tokenUrl} onChange={set("tokenUrl")} placeholder="https://idp.example.com/oauth2/token" hint={t("ai.oidc.tokenUrlHint")} />
                <div className="form-grid">
                  <TextField label={t("ai.oidc.clientId")} value={form.clientId} onChange={set("clientId")} hint={t("ai.oidc.optionalWithJson")} />
                  <TextField label={t("ai.oidc.keyId")} value={form.keyId} onChange={set("keyId")} hint={t("ai.oidc.optionalWithJson")} />
                </div>
                <TextField
                  label={t("ai.oidc.p12Password")}
                  type="password"
                  autoComplete="new-password"
                  value={form.p12Password}
                  onChange={set("p12Password")}
                  placeholder={editing && editing.hasP12Password ? t("ai.keyLeaveBlank") : ""}
                  hint={t("ai.oidc.optionalWithJson")}
                />
                <TextField label={t("ai.oidc.scopes")} value={form.scopes} onChange={set("scopes")} hint={t("ai.oidc.scopesHint")} />
                <TextField label={t("ai.maxTokens")} type="number" min="1" value={form.maxTokens} onChange={set("maxTokens")} />
              </div>
            </details>
          )}
          <ErrorBox error={error} />
          <div className="row end wrap">
            <button type="button" className="btn btn-secondary" onClick={() => setShowForm(false)}>
              <FiX aria-hidden="true" /> {t("common.cancel")}
            </button>
            <button type="button" className="btn btn-secondary" onClick={testConnection} disabled={testing || busy}>
              {testing ? <span className="spinner spinner-sm" aria-hidden="true" /> : <FiActivity aria-hidden="true" />} {testing ? t("ai.test.testing") : t("ai.test.button")}
            </button>
            <button type="submit" className="btn btn-primary" disabled={busy}>
              <FiSave aria-hidden="true" /> {editing ? t("common.save") : t("ai.addSubscription")}
            </button>
          </div>
          <ErrorConsole text={failure} />
          <ErrorConsole text={reproduce} title={t("ai.test.reproduce")} />
        </form>
      </Modal>

      <Modal show={!!sharing} title={t("ai.shareTitle")} onClose={() => setSharing(null)}>
        <p className="muted">{t("ai.shareIntro")}</p>
        <form className="row" onSubmit={addShare}>
          <label htmlFor="share-email" className="sr-only">
            {t("auth.email")}
          </label>
          <input id="share-email" className="input" type="email" list="share-suggestions" value={shareEmail} onChange={(e) => setShareEmail(e.target.value)} placeholder={t("ai.shareEmailPlaceholder")} />
          <datalist id="share-suggestions">
            {suggestions.map((s) => (
              <option key={s.email} value={s.email} label={memberLabel(s)} />
            ))}
          </datalist>
          <button type="submit" className="btn btn-primary btn-sm" disabled={!shareEmail.trim()}>
            <FiPlus aria-hidden="true" /> {t("ai.shareAdd")}
          </button>
        </form>
        {shares.length === 0 ? (
          <p className="muted small">{t("ai.shareEmpty")}</p>
        ) : (
          <ul className="plain-list">
            {shares.map((s) => (
              <li key={s.userId} className="list-row">
                <span>{memberLabel(s)}</span>
                <button type="button" className="icon-btn danger" onClick={() => removeShare(s.userId)} aria-label={t("ai.shareRemove")}>
                  <FiTrash2 />
                </button>
              </li>
            ))}
          </ul>
        )}
      </Modal>

      <ConfirmModal
        show={!!deleting}
        title={t("ai.deleteTitle")}
        body={deleting ? t("ai.deleteBody", { name: deleting.name || deleting.provider }) : ""}
        confirmLabel={t("common.delete")}
        onConfirm={() => {
          const c = deleting;
          if (!c) return;
          setDeleting(null);
          tryIt(() => ai.deleteConnection(c.id));
        }}
        onCancel={() => setDeleting(null)}
      />
    </div>
  );
};

export default Subscriptions;
