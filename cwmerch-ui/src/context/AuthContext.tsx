import { type ReactNode, createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { api, TOKEN_KEY, UNAUTHORIZED_EVENT } from "../api/client";
import type { GlobalRole, MFAChallengeResponse, UserMeResponse, UserResponse } from "../api/types";
import { isAdminRole } from "../lib/util";

export type SessionUser = UserResponse & Partial<Omit<UserMeResponse, keyof UserResponse>>;
// A sign-in either opens the session or asks for the second factor.
export type LoginResult = Partial<SessionUser> & Partial<MFAChallengeResponse>;

interface Auth {
  user: SessionUser | null;
  isAdmin: boolean;
  isSuperuser: boolean;
  setSession: (userResponse?: LoginResult | null) => void;
  clearSession: () => void;
  login: (email: string, password: string) => Promise<LoginResult>;
  loginWithToken: (token: string) => Promise<UserMeResponse>;
  logout: () => Promise<void>;
  refreshMe: () => Promise<UserMeResponse>;
}

const USER_KEY = "cwmerch.user";

const readUser = (): SessionUser | null => {
  try {
    const raw = localStorage.getItem(USER_KEY);
    const token = localStorage.getItem(TOKEN_KEY);
    if (!raw || !token) return null;
    return { ...JSON.parse(raw), token };
  } catch {
    return null;
  }
};

const AuthContext = createContext<Auth | null>(null);

export const AuthProvider = ({ children }: { children: ReactNode }) => {
  const [user, setUser] = useState<null | UserResponse & Partial<Omit<UserMeResponse, keyof UserResponse>> | { token: string; id: string; email: string; username: string; displayName: string; name: string; surname: string; role: GlobalRole; picture?: string; pictureX: number; pictureY: number; mfaEnabled: boolean; createdAt: string; updatedAt: string; i18nCode?: string }>(readUser);

  const setSession = useCallback((userResponse?: LoginResult | null) => {
    if (!userResponse || !userResponse.token) return;
    try {
      localStorage.setItem(TOKEN_KEY, userResponse.token);
      const { token: _token, ...rest } = userResponse;
      localStorage.setItem(USER_KEY, JSON.stringify(rest));
    } catch {
      /* storage unavailable: session lives in memory only */
    }
    setUser(userResponse as SessionUser);
  }, []);

  const clearSession = useCallback(() => {
    try {
      localStorage.removeItem(TOKEN_KEY);
      localStorage.removeItem(USER_KEY);
    } catch {
      /* ignore */
    }
    setUser(null);
  }, []);

  useEffect(() => {
    const onUnauthorized = () => clearSession();
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, [clearSession]);

  const refreshMe = useCallback(async () => {
    const { data } = await api.get<UserMeResponse>("/v1/users/me");
    setUser((prev) => {
      if (!prev) return prev;
      const next = { ...prev, ...data, token: prev.token };
      try {
        const { token: _token, ...rest } = next;
        localStorage.setItem(USER_KEY, JSON.stringify(rest));
      } catch {
        /* ignore */
      }
      return next;
    });
    return data;
  }, []);

  // Refresh the profile once on load (a stale/revoked token 401s and clears).
  useEffect(() => {
    if (user?.token) refreshMe().catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // loginWithToken completes an OIDC / checkout-created session from a bare JWT.
  const loginWithToken = useCallback(
    async (token: string) => {
      const { data } = await api.get<UserMeResponse>("/v1/users/me", { headers: { Authorization: `Bearer ${token}` } });
      setSession({ ...data, token });
      return data;
    },
    [setSession]
  );

  const login = useCallback(
    async (email: string, password: string) => {
      const { data } = await api.post<LoginResult>("/v1/users/login", { email, password });
      if (data?.mfaRequired) return data;
      setSession(data);
      return data;
    },
    [setSession]
  );

  const logout = useCallback(async () => {
    try {
      await api.post("/v1/users/logout", {});
    } catch {
      /* audit only */
    }
    clearSession();
  }, [clearSession]);

  const value = useMemo<Auth>(
    () => ({
      user,
      isAdmin: !!user && isAdminRole(user.role),
      isSuperuser: user?.role === "superuser",
      setSession,
      clearSession,
      login,
      loginWithToken,
      logout,
      refreshMe,
    }),
    [user, setSession, clearSession, login, loginWithToken, logout, refreshMe]
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
};

export const useAuth = () => useContext(AuthContext) as Auth;
