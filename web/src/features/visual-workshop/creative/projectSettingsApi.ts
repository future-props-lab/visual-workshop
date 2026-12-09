import type { components } from "@generated/api";
import { api, unwrap } from "@platform/api/client";
export type ProjectSetting = components["schemas"]["ProjectSettingOut"];
export type SettingImpact = Omit<components["schemas"]["SettingImpact"], "affected"> & { affected: components["schemas"]["SettingImpactItem"][] };
export type SettingAssociation = components["schemas"]["SettingAssociation"];
export const settingsKey = (project: string) => ["visual-project-settings", project] as const;
const root = "/v1/visual-workshop/projects/{project_id}/settings";
export async function listSettings(project_id: string, signal?: AbortSignal) {
  return unwrap(await api.GET(root, { params: { path: { project_id } }, signal }));
}
export async function createSetting(project_id: string, value: Pick<ProjectSetting, "kind" | "title" | "design">) {
  return unwrap(await api.POST(root, { params: { path: { project_id } }, body: value }));
}
export async function updateSetting(value: ProjectSetting, confirmation?: string) {
  return unwrap(await api.PUT("/v1/visual-workshop/projects/{project_id}/settings/{setting_id}", {
    params: { path: { project_id: value.project_id, setting_id: value.id } },
    body: { title: value.title, design: value.design, expected_revision: value.revision, confirmation },
  }));
}
export async function settingImpact(value: ProjectSetting, card_id?: string) {
  const impact = await unwrap(await api.GET("/v1/visual-workshop/projects/{project_id}/settings/{setting_id}/impact", {
    params: { path: { project_id: value.project_id, setting_id: value.id }, query: { card_id } },
  }));
  return { ...impact, affected: impact.affected ?? [] };
}
export async function cardSettingImpact(card_id: string) {
  const impact = await unwrap(await api.GET("/v1/visual-workshop/asset-cards/{card_id}/settings/impact", {
    params: { path: { card_id } },
  }));
  return { ...impact, affected: impact.affected ?? [] };
}
export async function associateSetting(value: ProjectSetting, body: Omit<SettingAssociation, "expected_revision" | "direction"> & { direction?: SettingAssociation["direction"] }) {
  return unwrap(await api.POST("/v1/visual-workshop/projects/{project_id}/settings/{setting_id}/association", {
    params: { path: { project_id: value.project_id, setting_id: value.id } },
    body: { direction: "card_to_setting", ...body, expected_revision: value.revision },
  }));
}
export const settingLabels = { character: "角色", scene: "场景", prop: "道具" } as const;
