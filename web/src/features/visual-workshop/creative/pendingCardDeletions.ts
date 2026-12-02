import type { CardDeletionInput } from "./cardManagementApi";
const event = "visual-card-deletion-pending";
const key = (owner: string) => `visual-card-deletion-pending:${owner}`;
export function readPendingDeletions(owner: string | null): CardDeletionInput[] {
  if (!owner) return [];
  try {
    const value = JSON.parse(localStorage.getItem(key(owner)) ?? "[]");
    return Array.isArray(value) ? value.filter(item => typeof item?.request_id === "string" && Array.isArray(item.card_ids) && typeof item.confirmation === "string") : [];
  } catch { return []; }
}
export function savePendingDeletion(owner: string | null, input: CardDeletionInput) {
  if (!owner) return;
  const values = readPendingDeletions(owner).filter(item => item.request_id !== input.request_id);
  try { localStorage.setItem(key(owner), JSON.stringify([...values, input])); } catch { /* The server receipt remains authoritative. */ }
  window.dispatchEvent(new Event(event));
}
export function forgetPendingDeletion(owner: string | null, request: string) {
  if (!owner) return;
  try { localStorage.setItem(key(owner), JSON.stringify(readPendingDeletions(owner).filter(item => item.request_id !== request))); } catch { /* Storage can be disabled. */ }
  window.dispatchEvent(new Event(event));
}
export const pendingDeletionEvent = event;
