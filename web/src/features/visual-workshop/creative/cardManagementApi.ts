import type { components } from "@generated/api";
import { api, unwrap } from "@platform/api/client";
import type { Card } from "./api";
export type CardDeletionImpact = components["schemas"]["CardDeletionImpact"];
export type CardCleanup = components["schemas"]["CardCleanupOut"];
export type CardDeletionInput = components["schemas"]["CardDeletionIn"];
export const cleanupKey = ["visual-card-cleanups"] as const;

export async function archiveCards(cards: Card[], archived: boolean) {
  return unwrap(await api.POST("/v1/visual-workshop/asset-cards/archive", { body: {
    expected_revisions: Object.fromEntries(cards.map(card => [card.id, card.revision])), archived,
  } }));
}
export async function deletionImpact(card_ids: string[], force_unlink = false) {
  return unwrap(await api.POST("/v1/visual-workshop/asset-cards/deletion-impact", { body: { card_ids, force_unlink } }));
}
export async function deleteCards(body: CardDeletionInput) {
  return unwrap(await api.POST("/v1/visual-workshop/asset-cards/deletions", { body }));
}
export async function pendingCleanups() {
  return unwrap(await api.GET("/v1/visual-workshop/asset-cards/cleanups"));
}
export async function getCleanup(request_id: string) {
  return unwrap(await api.GET("/v1/visual-workshop/asset-cards/cleanups/{request_id}", { params: { path: { request_id } } }));
}
export async function retryCleanup(request_id: string) {
  return unwrap(await api.POST("/v1/visual-workshop/asset-cards/cleanups/{request_id}/retry", { params: { path: { request_id } } }));
}
