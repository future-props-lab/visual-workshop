import { expect, it } from "vitest";
import type { Script } from "../src/features/visual-workshop/creative/api";
import { newBlock } from "../src/features/visual-workshop/creative/scriptBlocks";
import { scriptBindingTargets, setScriptCardBinding } from "../src/features/visual-workshop/creative/scriptCardBindings";

const script = (): Script => ({ revision: 3, episodes: [{ id: "episode", title: "第一集", scenes: [
  { id: "lab", title: "实验室", location: "实验室", characters: "冈部、红莉栖", props: "手机、微波炉",
    character_card_ids: ["unrelated"], shots: [{ id: "shot", title: "对话", text: "冈部：开始实验。\n\n",
      blocks: [{ ...newBlock("dialogue", "冈部：开始实验。"), speaker_name: "冈部" }] }] },
  { id: "roof", title: "屋顶", characters: "冈部", props: "手机", shots: [] },
] }] } as Script);

it("offers named characters across scenes, explicit props, and stable scene IDs", () => {
  const value = script();
  expect(scriptBindingTargets(value, "character").map(t => [t.label, t.sceneIds])).toEqual([
    ["冈部", ["lab", "roof"]], ["红莉栖", ["lab"]],
  ]);
  expect(scriptBindingTargets(value, "prop").map(t => t.label)).toEqual(["手机", "微波炉"]);
  expect(scriptBindingTargets(value, "scene").map(t => t.id)).toEqual(["lab", "roof"]);
});

it("persists a character independently of the card title and preserves script text and unrelated references", () => {
  const original = script();
  const target = scriptBindingTargets(original, "character")[0];
  const bound = setScriptCardBinding(original, "character", "coat-variant", target, true);
  expect(bound.revision).toBe(3);
  const scenes = bound.episodes[0].scenes;
  expect(scenes.every(scene => scene.character_bindings?.["冈部"] === "coat-variant")).toBe(true);
  expect(scenes[0].character_card_ids).toEqual(["unrelated", "coat-variant"]);
  expect(scenes[0].shots[0].blocks[0]).toEqual({ ...original.episodes[0].scenes[0].shots[0].blocks[0], speaker_card_id: "coat-variant" });
  expect(original.episodes[0].scenes[0].character_bindings).toBeUndefined();
  const unbound = setScriptCardBinding(bound, "character", "coat-variant", target, false);
  expect(unbound.episodes[0].scenes[0].character_card_ids).toEqual(["unrelated"]);
  expect(unbound.episodes[0].scenes[0].shots[0].blocks[0].speaker_card_id).toBeNull();
});

it("binds and removes named props without dropping another subject using the same card", () => {
  let value = script();
  for (const target of scriptBindingTargets(value, "prop")) value = setScriptCardBinding(value, "prop", "device", target, true);
  value = setScriptCardBinding(value, "prop", "device", scriptBindingTargets(value, "prop")[0], false);
  expect(value.episodes[0].scenes[0].prop_bindings).toEqual({ "微波炉": "device" });
  expect(value.episodes[0].scenes[0].prop_card_ids).toEqual(["device"]);
  expect(value.episodes[0].scenes[1].prop_card_ids).toEqual([]);
});

it("binds only the selected scene and refuses to overwrite existing subject bindings", () => {
  const value = script();
  const target = scriptBindingTargets(value, "scene")[0];
  const bound = setScriptCardBinding(value, "scene", "lab-card", target, true);
  expect(bound.episodes[0].scenes[0].scene_card_id).toBe("lab-card");
  expect(bound.episodes[0].scenes[1].scene_card_id).toBeUndefined();
  expect(() => setScriptCardBinding(bound, "scene", "new-card", scriptBindingTargets(bound, "scene")[0], true)).toThrow("已绑定其他");
});

it("includes dialogue-only and legacy names plus stored bindings after script metadata changes", () => {
  const value = script();
  const scene = value.episodes[0].scenes[0];
  scene.characters = "";
  scene.shots[0].blocks[0].speaker_name = "";
  scene.prop_bindings = { "旧道具": "old-card" };
  expect(scriptBindingTargets(value, "character")[0].label).toBe("冈部");
  expect(scriptBindingTargets(value, "prop").find(t => t.label === "旧道具")?.cardIds).toEqual(["old-card"]);
});
