import { useCallback, useEffect, useState } from "react";
import { api, asArray } from "../../api/client";
import type { AIConnection, AIConnectionACL, AiConnectionPayload, AIConversation, AIConversationView, AIProvider, AiShareableContact, ChatResponse } from "../../api/types";

const BASE = "/v1/ai";

// searchShareable powers the share picker's autocomplete: [{email, name, surname}].
export const searchShareable = async (q: string) => {
  try {
    return asArray((await api.get<AiShareableContact[]>(`${BASE}/shareable-emails`, { params: { q } })).data);
  } catch {
    return [];
  }
};

// useAi ports cwclock's Redux AI slice to a hook: providers, connections
// (subscriptions; the first is the default), conversations, and the calls.
export const useAi = () => {
  const [providers, setProviders] = useState<AIProvider[]>([]);
  const [connections, setConnections] = useState<AIConnection[]>([]);
  const [conversations, setConversations] = useState<AIConversation[]>([]);
  const [loaded, setLoaded] = useState(false);

  const loadConnections = useCallback(async () => {
    try {
      const { data } = await api.get<AIConnection[]>(`${BASE}/connections/`);
      setConnections(asArray(data));
    } catch {
      setConnections([]);
    } finally {
      setLoaded(true);
    }
  }, []);

  const loadConversations = useCallback(async () => {
    try {
      const { data } = await api.get<AIConversation[]>(`${BASE}/conversations/`);
      setConversations(asArray(data, "conversations"));
    } catch {
      setConversations([]);
    }
  }, []);

  const loadProviders = useCallback(async () => {
    try {
      const { data } = await api.get<AIProvider[]>(`${BASE}/providers`);
      setProviders(asArray(data));
    } catch {
      setProviders([]);
    }
  }, []);

  useEffect(() => {
    loadConnections();
    loadConversations();
    loadProviders();
  }, [loadConnections, loadConversations, loadProviders]);

  const createConnection = async (fields: AiConnectionPayload) => {
    await api.post<AIConnection>(`${BASE}/connections/`, fields);
    await loadConnections();
  };
  const updateConnection = async (id: string, fields: AiConnectionPayload) => {
    await api.put<AIConnection>(`${BASE}/connections/${id}`, fields);
    await loadConnections();
  };
  const deleteConnection = async (id: string) => {
    await api.delete(`${BASE}/connections/${id}`);
    await loadConnections();
  };
  // reorder: the first id becomes the default subscription.
  const reorderConnections = async (ids: string[]) => {
    const { data } = await api.post<AIConnection[]>(`${BASE}/connections/order`, { ids, connectionIds: ids });
    if (Array.isArray(data)) setConnections(data);
    else await loadConnections();
  };

  const listShares = async (id: string) => asArray((await api.get<AIConnectionACL[]>(`${BASE}/connections/${id}/shares`)).data);
  const share = async (id: string, email: string) => asArray((await api.post<AIConnectionACL[]>(`${BASE}/connections/${id}/shares`, { email, role: "user" })).data);
  const unshare = (id: string, userId: string) => api.delete(`${BASE}/connections/${id}/shares/${userId}`);

  const getConversation = async (id: string) => (await api.get<AIConversationView>(`${BASE}/conversations/${id}`)).data;
  const deleteConversations = async ({ ids, all }: { ids?: string[]; all?: boolean }) => {
    await api.delete(`${BASE}/conversations/`, { data: all ? { all: true } : { ids } });
    await loadConversations();
  };
  const chat = async ({ message, conversationId, connectionId }: { message: string; conversationId?: string | null; connectionId?: string }) =>
    (
      await api.post<ChatResponse>(`${BASE}/chat`, {
        message,
        ...(conversationId ? { conversationId } : {}),
        ...(connectionId ? { connectionId } : {}),
      })
    ).data;

  return {
    providers,
    connections,
    conversations,
    loaded,
    loadConnections,
    loadConversations,
    createConnection,
    updateConnection,
    deleteConnection,
    reorderConnections,
    listShares,
    share,
    unshare,
    searchShareable,
    getConversation,
    deleteConversations,
    chat,
  };
};

export type Ai = ReturnType<typeof useAi>;
