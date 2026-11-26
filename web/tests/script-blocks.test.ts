import { describe, it, expect } from "vitest";
import {
  blocksText,
  blockPrefix,
  newBlock,
} from "../src/features/visual-workshop/creative/scriptBlocks";
import {
  nodeParameters,
  configuredDurationLabel,
} from "../src/features/visual-workshop/storyboard/nodeParameters";
import { emptyShot } from "../src/features/visual-workshop/storyboard/shotPlans";
import type { VisualCanvasNode } from "../src/features/visual-workshop/api";

describe("Block text projection", () => {
  it("retains exact punctuation, whitespace and UTF-16 selection prefix", () => {
    const a = {
      ...newBlock("dialogue", "甲（惊讶）：😀你好"),
      separator: "\r\n\r\n",
    };
    const b = { ...newBlock("sound", "声音：雨声"), separator: "" };
    expect(blocksText([a, b])).toBe("甲（惊讶）：😀你好\r\n\r\n声音：雨声");
    expect(blockPrefix(a)).toBe("甲（惊讶）：");
    expect(blockPrefix(b)).toBe("");
  });
});
describe("generation node is parameter source", () => {
  const shot = { ...emptyShot("镜头"), duration: 99, video_node_id: "video" };
  const make = (duration: number) =>
    ({
      id: "video",
      kind: "video",
      title: "生成节点",
      generation_draft: { duration, resolution: "1080p" },
    }) as VisualCanvasNode;
  it("ignores historical independent shot duration and reads current configuration", () => {
    expect(nodeParameters(shot, [make(8)]).label).toBe("8秒");
    expect(nodeParameters(shot, [make(12)]).label).toBe("12秒");
    expect(nodeParameters(shot, [make(12)]).draft?.resolution).toBe("1080p");
  });
  it("handles unbound, removed and automatic values", () => {
    expect(nodeParameters({ ...shot, video_node_id: null }, []).label).toBe(
      "未绑定生成节点",
    );
    expect(nodeParameters(shot, []).label).toBe("原生成节点已删除");
    expect(nodeParameters(shot, [make(-1)]).label).toBe("自动时长");
  });
  it("does not double-count shared production nodes or treat unknown as zero", () => {
    expect(
      configuredDurationLabel([shot, { ...shot, id: "another" }], [make(8)]),
    ).toBe("8秒已配置");
    expect(configuredDurationLabel([shot], [])).toBe("0秒已配置 · 1项待确定");
  });
});

it("keeps paragraph boundaries when a final legacy block moves into the middle", async () => {
  const { withBlockBoundaries } = await import(
    "../src/features/visual-workshop/creative/scriptBlocks"
  );
  const blocks = [
    {
      id: "old-final",
      kind: "narrative",
      text: "最后一段",
      separator: "",
      speaker_name: "",
      speaker_card_id: null,
    },
    {
      id: "other",
      kind: "narrative",
      text: "另一段",
      separator: "\n",
      speaker_name: "",
      speaker_card_id: null,
    },
  ] as any;
  expect(blocksText(withBlockBoundaries(blocks))).toBe("最后一段\n\n另一段\n");
  expect(blocks[0].separator).toBe("");
});

it("orbits and zooms the preview without changing its target or the source view", async () => {
  const { orbitPreview } = await import(
    "../src/features/visual-workshop/creative/scriptPreviewCamera"
  );
  const source = {
    position: { x: 9, y: 7, z: 11 },
    target: { x: 0, y: 0.5, z: 0 },
  };
  const original = structuredClone(source),
    rotated = orbitPreview(source, 20, 10),
    zoomed = orbitPreview(source, 0, 0, -0.2);
  expect(source).toEqual(original);
  expect(rotated.target).toEqual(source.target);
  expect(rotated.position).not.toEqual(source.position);
  const distance = (v: typeof source) =>
    Math.hypot(
      v.position.x - v.target.x,
      v.position.y - v.target.y,
      v.position.z - v.target.z,
    );
  expect(distance(rotated)).toBeCloseTo(distance(source));
  expect(distance(zoomed)).toBeLessThan(distance(source));
  expect(Number.isFinite(orbitPreview(source, 0, 100000).position.x)).toBe(
    true,
  );
});
