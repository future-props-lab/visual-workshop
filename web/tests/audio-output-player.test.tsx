// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { AudioOutputPlayer, audioPeaks, audioTime } from "../src/features/visual-workshop/board/AudioOutputPlayer";

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
afterEach(() => vi.restoreAllMocks());
it("normalizes actual multichannel peaks and retains silence", () => {
  expect(audioPeaks([new Float32Array([0, 0, 0, 0])], 2)).toEqual([0, 0]);
  expect(audioPeaks([new Float32Array([0, 0, 0, 0]), new Float32Array([0.5, 0, -1, 0])], 2)).toEqual([0.5, 1]);
  expect(audioPeaks([], 2)).toEqual([]);
  expect(audioTime(75.9)).toBe("1:15");
  expect(audioTime(Infinity)).toBe("0:00");
});
it("plays, pauses, mutes and updates time with real media-element events", async () => {
  const host = document.createElement("div"); document.body.append(host);
  const root = createRoot(host);
  const play = vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(async function(this: HTMLMediaElement) { this.dispatchEvent(new Event("play")); });
  const pause = vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(function(this: HTMLMediaElement) { this.dispatchEvent(new Event("pause")); });
  try {
    await act(async () => root.render(<AudioOutputPlayer src="blob:audio" title="杯子轻放.wav" />));
    const audio = host.querySelector("audio")!;
    Object.defineProperty(audio, "duration", { configurable: true, value: 4 });
    await act(async () => { audio.currentTime = 1; audio.dispatchEvent(new Event("loadedmetadata")); audio.dispatchEvent(new Event("timeupdate")); });
    expect(host.querySelector("output")?.textContent).toBe("0:01 / 0:04");
    expect((host.querySelector('input[aria-label="音频播放进度"]') as HTMLInputElement).disabled).toBe(false);
    await act(async () => (host.querySelector('[aria-label="播放音频"]') as HTMLButtonElement).click());
    expect(play).toHaveBeenCalledOnce();
    expect(host.querySelector('[aria-label="暂停音频"]')).not.toBeNull();
    Object.defineProperty(audio, "paused", { configurable: true, value: false });
    await act(async () => (host.querySelector('[aria-label="暂停音频"]') as HTMLButtonElement).click());
    expect(pause).toHaveBeenCalledOnce();
    await act(async () => (host.querySelector('[aria-label="静音"]') as HTMLButtonElement).click());
    expect(audio.muted).toBe(true);
    expect(host.querySelector('a[download="杯子轻放.wav"]')).not.toBeNull();
    await act(async () => audio.dispatchEvent(new Event("error")));
    expect(host.querySelector('[role="alert"]')?.textContent).toContain("音频不可播放");
  } finally { act(() => root.unmount()); host.remove(); }
});
