import type { ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useApplicationSession } from "@fpl/core-ui/auth";
import { ApplicationEditorSession } from "./ApplicationEditorSession";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { SessionContext, type AuthMe } from "@app/StudioSession";
import { LoadingState } from "@shared/ui/LoadingState";
import {
  AUTH_REQUIRED_EVENT,
  applySessionHeaders,
} from "@platform/api/studioAuth";
const request = (path: string, init?: RequestInit) =>
  fetch(
    applySessionHeaders(
      new Request(new URL(path, location.origin), {
        ...init,
        credentials: "same-origin",
      }),
    ),
  );

/** This app owns its identity DTO, permissions and editor. Core shares only the session protocol. */
export function StudioAuthGate({ children }: { children: ReactNode }) {
  const client = useQueryClient();
  const session = useApplicationSession<AuthMe>({
    application: "dsh-visual-workshop",
    entryPath: "/apps/visual-workshop",
    expiredEvent: AUTH_REQUIRED_EVENT,
    request,
    identityChanged: () => client.clear(),
  });
  if (session.checking)
    return <LoadingState label="正在连接应用…" variant="page" />;
  if (!session.me)
    return (
      <main className="auth-screen">
        <section className="auth-card">
          <h1>视觉创作工坊</h1>
          <p role="status">{session.error}</p>
          <button
            className="btn primary"
            disabled={session.busy}
            onClick={() => void session.signIn()}
          >
            {session.busy ? "正在连接 Core…" : "使用 Core 账号登录"}
          </button>
        </section>
      </main>
    );
  const me = session.me;
  return (
    <SessionContext.Provider
      value={{ me, refresh: session.refresh, logout: session.logout }}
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
