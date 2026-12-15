import { expect, it } from "vitest";
import { removeScriptEntry, resolveScriptDeletionTarget } from "../src/features/visual-workshop/creative/scriptTreeCommands";
import type { Script } from "../src/features/visual-workshop/creative/api";

const episodes = [{ id: "episode", scenes: [
  { id: "group", shots: [{ id: "shot" }, { id: "other-shot" }] },
  { id: "destination", shots: [{ id: "existing" }] },
  { id: "empty", shots: [] },
] }, { id: "unrelated", scenes: [] }] as unknown as Script["episodes"];
it.each([
  { episode: "missing" },
  { episode: "episode", group: "missing" },
  { episode: "episode", group: "group", scene: "missing" },
  { episode: "episode", group: "missing", scene: "shot" },
  { episode: "episode", scene: "shot" },
  { episode: "episode", group: "" },
  { episode: "episode", group: "group", scene: "" },
])("rejects the exact missing target without falling back to a parent: %j", target => {
  const before = JSON.stringify(episodes);
  expect(resolveScriptDeletionTarget(episodes, target)).toBeNull();
  expect(removeScriptEntry(episodes, target, "destination")).toBeNull();
  expect(JSON.stringify(episodes)).toBe(before);
});
it("removes a valid shot without changing siblings or the source tree", () => {
  const result = removeScriptEntry(episodes, { episode: "episode", group: "group", scene: "shot" }, "")!;
  expect(result.kind).toBe("shot");
  expect(result.episodes[0].scenes[0].shots.map(s => s.id)).toEqual(["other-shot"]);
  expect(result.episodes[0].scenes[1]).toBe(episodes[0].scenes[1]);
  expect(result.episodes[1]).toBe(episodes[1]);
  expect(episodes[0].scenes[0].shots).toHaveLength(2);
});
it("requires a live distinct destination for a nonempty group", () => {
  const target = { episode: "episode", group: "group" };
  for (const destination of ["", "missing", "group"]) expect(removeScriptEntry(episodes, target, destination)).toBeNull();
  const result = removeScriptEntry(episodes, target, "destination")!;
  expect(result.episodes[0].scenes.map(g => g.id)).toEqual(["destination", "empty"]);
  expect(result.episodes[0].scenes[0].shots.map(s => s.id)).toEqual(["existing", "shot", "other-shot"]);
});
it("preserves valid empty-group and whole-episode deletion", () => {
  const group = removeScriptEntry(episodes, { episode: "episode", group: "empty" }, "")!;
  expect(group.kind).toBe("group");expect(group.episodes[0].scenes.map(g => g.id)).toEqual(["group", "destination"]);
  const episode = removeScriptEntry(episodes, { episode: "episode" }, "")!;
  expect(episode.kind).toBe("episode");expect(episode.episodes).toEqual([episodes[1]]);
});
