import { ApplicationEditorSession } from "./ApplicationEditorSession";
import {
  editorSessionScope,
  withClosedEditorSession,
} from "@fpl/core-ui/lifecycle";
import { useState, useEffect, type ReactNode } from "react";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { SessionContext, type AuthMe } from "@app/StudioSession";
import { LoadingState } from "@shared/ui/LoadingState";
import { AUTH_REQUIRED_EVENT } from "@platform/api/studioAuth";

export function StudioAuthGate({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<AuthMe | null>(null);
  const [checking, setChecking] = useState(true);
  const [error, setError] = useState("");
  const refresh = async () => {
    const response = await fetch("/v1/auth/me", { credentials: "same-origin" });
    if (!response.ok) throw new Error("请使用 Core 账号登录。");
    setMe(await response.json());
  };
  useEffect(() => {
    let cancelled = false;
    const signIn = async () => {
      try {
        const fragment = new URLSearchParams(location.hash.slice(1));
        const ticket = fragment.get("code");
        if (ticket) {
          history.replaceState(null, "", location.pathname + location.search);
          const response = await fetch("/v1/app/session", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ ticket, state: fragment.get("state") }),
          });
          if (!response.ok) throw new Error("登录链接已失效，请重新打开应用。");
        }
        if (!cancelled) await refresh();
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : "连接失败");
      } finally {
        if (!cancelled) setChecking(false);
      }
    };
    void signIn();
    const expired = () => {
      setMe(null);
      setError("登录已失效，请重新通过 Core 登录。");
    };
    window.addEventListener(AUTH_REQUIRED_EVENT, expired);
    return () => {
      cancelled = true;
      window.removeEventListener(AUTH_REQUIRED_EVENT, expired);
    };
  }, []);
  if (checking) return <LoadingState label="正在连接应用…" variant="page" />;
  if (!me)
    return (
      <main className="auth-screen">
        <section className="auth-card">
          <h1>视觉创作工坊</h1>
          <p role="status">{error}</p>
          <button
            className="btn primary"
            onClick={() => {
              void fetch("/v1/app/login", { method: "POST" })
                .then(async (response) => {
                  if (!response.ok) throw new Error("Core 账号服务尚未连接。");
                  return response.json();
                })
                .then((result) => location.assign(result.url))
                .catch((error) => setError(error.message));
            }}
          >
            使用 Core 账号登录
          </button>
        </section>
      </main>
    );
  return (
    <SessionContext.Provider
      value={{
        me,
        refresh,
        logout: () =>
          withClosedEditorSession(
            editorSessionScope("dsh-visual-workshop", me.user.id),
            async () => {
              const csrf =
                document.cookie
                  .split(";")
                  .map((x) => x.trim())
                  .find((x) => x.startsWith("dsh_visual_workshop_csrf="))
                  ?.split("=")[1] || "";
              const response = await fetch("/v1/auth/logout", {
                method: "POST",
                headers: { "X-CSRF-Token": csrf },
              });
              if (!response.ok) throw new Error("退出失败");
              setMe(null);
            },
          ),
      }}
    >
      <AccountAccessProvider
        userId={me.user.id}
        permissions={me.permission_keys || []}
      >
        <ApplicationEditorSession owner={me.user.id}>
          {children}
        </ApplicationEditorSession>
      </AccountAccessProvider>
    </SessionContext.Provider>
  );
}
