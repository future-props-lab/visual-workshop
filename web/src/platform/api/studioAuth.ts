import { getEditorSessionId } from "@fpl/core-ui/lifecycle";
export const AUTH_REQUIRED_EVENT = "future-props:auth-required";

export function getCsrfToken(): string {
  const name = "dsh_visual_workshop_csrf=";
  const item = document.cookie
    .split(";")
    .map((value) => value.trim())
    .find((value) => value.startsWith(name));
  return item ? decodeURIComponent(item.slice(name.length)) : "";
}

export function applySessionHeaders(request: Request): Request {
  if (!["GET", "HEAD", "OPTIONS"].includes(request.method.toUpperCase())) {
    const editor = getEditorSessionId("dsh-visual-workshop");
    if (editor) request.headers.set("X-FPL-Editor-Session", editor);
    const csrf = getCsrfToken();
    if (csrf) request.headers.set("X-CSRF-Token", csrf);
  }
  return request;
}

export function notifyAuthRequired(): void {
  window.dispatchEvent(new Event(AUTH_REQUIRED_EVENT));
}
