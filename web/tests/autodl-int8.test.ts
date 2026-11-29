import { describe, expect, it } from "vitest";
import { autodlPresets } from "../src/features/models/catalog/autodlPresets";
import {
  videoChoices,
  videoRequestParameters,
  videoSelectionError,
  type VideoCapabilities,
} from "../src/features/models/generation/videoCapabilities";

// Public capability response for the official minimax_h3_adl_int8 workflow.
const caps: VideoCapabilities = {
  duration_min: 1,
  duration_max: 15,
  default_duration: 5,
  supports_auto_duration: false,
  resolutions: ["768p"],
  ratios: ["9:16", "16:9"],
  default_resolution: "768p",
  default_ratio: "9:16",
  resolution_ratios: { "768p": ["9:16", "16:9"] },
  reference_limits: { image: 6, audio: 3, video: 0 },
  reference_minimums: { image: 1, audio: 0, video: 0 },
  reference_mime_types: {
    image: ["image/jpeg", "image/png", "image/webp"],
    audio: ["audio/mpeg", "audio/wav", "audio/flac"],
  },
  audio_only: false,
  supported_modes: ["reference"],
  supports_prompt: true,
  prompt_required: true,
  max_prompt_length: 15000,
  supports_watermark: false,
  supports_generate_audio: false,
  supports_seed: true,
  seed_minimum: 0,
  seed_maximum: 999999999999999,
};

const valid = {
  mode: "reference",
  prompt: "人物走向镜头",
  duration: 5,
  resolution: "768p",
  ratio: "9:16",
  image: 1,
  audio: 0,
  video: 0,
};

describe("AutoDL H3 INT8 video options", () => {
  it("offers the new preset and renders only supported duration and size choices", () => {
    expect(autodlPresets.find(({ value }) => value === "minimax_h3_adl_int8"))
      .toMatchObject({ label: "H3极速生视频(质量高并发高)" });
    const choices = videoChoices(caps, false, "768p");
    expect(choices.resolutions).toEqual(["768p"]);
    expect(choices.ratios).toEqual(["9:16", "16:9"]);
    expect(choices.durations.map(({ value }) => Number(value)))
      .toEqual(Array.from({ length: 15 }, (_, index) => index + 1));
  });

  it("accepts minimum and maximum inputs and omits unsupported provider parameters", () => {
    expect(videoSelectionError(caps, { ...valid, duration: 1, seed: "0" })).toBe("");
    expect(videoSelectionError(caps, {
      ...valid, duration: 15, ratio: "16:9", image: 6, audio: 3,
      prompt: "字".repeat(15000), seed: "999999999999999",
    })).toBe("");
    expect(videoRequestParameters(caps, {
      resolution: "768p", ratio: "16:9", watermark: true, generateAudio: true, seed: "0",
    })).toEqual({
      resolution: "768p", ratio: "16:9", workflow_parameters: { seed: 0 },
    });
    expect(videoRequestParameters(caps, {
      resolution: "768p", ratio: "9:16", watermark: false, generateAudio: false,
    }).workflow_parameters).toEqual({ seed: null });
  });

  it.each([
    { image: 0 },
    { image: 7 },
    { audio: 4 },
    { video: 1 },
    { mode: "text" },
    { prompt: " " },
    { prompt: "字".repeat(15001) },
    { duration: 0 },
    { duration: 16 },
    { resolution: "480p" },
    { ratio: "1:1" },
    { seed: "-1" },
    { seed: "1000000000000000" },
    { files: [{ media_kind: "image", mime_type: "image/gif", byte_size: 1 }] },
  ])("rejects a selection outside the model capabilities (case %#)", (overrides) => {
    expect(videoSelectionError(caps, { ...valid, ...overrides })).not.toBe("");
  });
});
