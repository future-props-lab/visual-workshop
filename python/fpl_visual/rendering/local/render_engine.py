from __future__ import annotations

import json
import math
import os
import select
import signal
import subprocess
import threading
from collections.abc import Callable
from functools import lru_cache
from pathlib import Path
from tempfile import TemporaryDirectory, TemporaryFile
from typing import BinaryIO

from PIL import Image

from fpl_visual.rendering.local.audio_transitions import (
    AUDIO_SEAM_KINDS,
    eased_progress,
    sweep_frequency,
)
from fpl_visual.rendering.local.evaluator import FrameSource, TimelineFrameRenderer
from fpl_visual.rendering.local.inputs import RenderCaptureFrame, RenderPlan
from fpl_visual.rendering.local.presets import RENDER_PRESETS
from fpl_visual.rendering.local.render_errors import RenderFailure, process_failure
from fpl_visual.rendering.local.speed import audio_speed_filters, source_time_us
from fpl_visual.rendering.local.timeline_ranges import frame_clips
from fpl_visual.rendering.local.video_sampling import source_frame_time
from fpl_visual.contracts.video_editor.timeline_document import (
    VideoEditorClip,
    VideoEditorTimelineDocument,
)


class RenderCancelled(RuntimeError):
    pass


@lru_cache(maxsize=128)
def _has_audio_stream(path: str) -> bool:
    try:
        result = subprocess.run(
            [
                "ffprobe",
                "-v",
                "error",
                "-select_streams",
                "a:0",
                "-show_entries",
                "stream=index",
                "-of",
                "json",
                path,
            ],
            check=True,
            capture_output=True,
            text=True,
        )
        return bool(json.loads(result.stdout).get("streams"))
    except (OSError, subprocess.CalledProcessError, ValueError, json.JSONDecodeError):
        return False


@lru_cache(maxsize=128)
def _video_dimensions(path: str) -> tuple[int, int] | None:
    try:
        result = subprocess.run(
            [
                "ffprobe",
                "-v",
                "error",
                "-select_streams",
                "v:0",
                "-show_entries",
                "stream=width,height",
                "-of",
                "json",
                path,
            ],
            check=True,
            capture_output=True,
            text=True,
        )
        stream = (json.loads(result.stdout).get("streams") or [{}])[0]
        width = int(stream.get("width") or 0)
        height = int(stream.get("height") or 0)
        return (width, height) if width > 0 and height > 0 else None
    except (OSError, subprocess.CalledProcessError, ValueError, TypeError, json.JSONDecodeError):
        return None


def _terminate_process_group(process: subprocess.Popen[bytes]) -> None:
    if process.poll() is not None:
        return
    try:
        os.killpg(process.pid, signal.SIGTERM)
    except ProcessLookupError:
        return
    try:
        process.wait(timeout=2)
    except subprocess.TimeoutExpired:
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        process.wait()


def _read_exact(
    stream: BinaryIO,
    size: int,
    *,
    cancel: threading.Event,
) -> bytes:
    descriptor = stream.fileno()
    was_blocking = os.get_blocking(descriptor)
    if was_blocking:
        os.set_blocking(descriptor, False)
    chunks = bytearray()
    try:
        while len(chunks) < size:
            if cancel.is_set():
                raise RenderCancelled("渲染已取消")
            readable, _, _ = select.select([descriptor], [], [], 0.1)
            if not readable:
                continue
            try:
                chunk = os.read(descriptor, size - len(chunks))
            except BlockingIOError:
                continue
            if not chunk:
                break
            chunks.extend(chunk)
    finally:
        if was_blocking:
            os.set_blocking(descriptor, True)
    return bytes(chunks)


def _write_all(
    stream: BinaryIO,
    payload: bytes,
    *,
    cancel: threading.Event,
) -> None:
    descriptor = stream.fileno()
    was_blocking = os.get_blocking(descriptor)
    if was_blocking:
        os.set_blocking(descriptor, False)
    view = memoryview(payload)
    written = 0
    try:
        while written < len(view):
            if cancel.is_set():
                raise RenderCancelled("渲染已取消")
            _, writable, _ = select.select([], [descriptor], [], 0.1)
            if not writable:
                continue
            try:
                count = os.write(descriptor, view[written:])
            except BlockingIOError:
                continue
            if count <= 0:
                raise BrokenPipeError("画面编码器已关闭输入管道")
            written += count
    finally:
        if was_blocking:
            os.set_blocking(descriptor, True)


def _wait_for_process(
    process: subprocess.Popen[bytes],
    *,
    cancel: threading.Event,
) -> int:
    while True:
        if cancel.is_set():
            _terminate_process_group(process)
            raise RenderCancelled("渲染已取消")
        try:
            return process.wait(timeout=0.1)
        except subprocess.TimeoutExpired:
            continue


def _run(args: list[str], *, cancel: threading.Event) -> None:
    with TemporaryFile() as diagnostic:
        process = subprocess.Popen(
            args,
            stdout=subprocess.DEVNULL,
            stderr=diagnostic,
            start_new_session=True,
        )
        try:
            returncode = _wait_for_process(process, cancel=cancel)
            if returncode:
                raise process_failure("音频合成", returncode, diagnostic)
        finally:
            _terminate_process_group(process)


# Coarse input seek lands near a keyframe; fine trim in the filtergraph then
# positions exactly. Output-side `-ss` after `-i` plus `setpts`/`fps` can leak
# preroll frames on B-frame sources (seen as ~1s-early in-points on export).
_DECODER_SEEK_PREROLL_US = 10_000_000


def _decoder_seek_plan(
    source_us: int, *, preroll_us: int = _DECODER_SEEK_PREROLL_US
) -> tuple[int, float]:
    """Return (coarse_input_us, fine_trim_seconds) for the pipe decoder.

    `coarse_input_us` is applied as `-ss` before `-i` (0 means omit).
    `fine_trim_seconds` is applied as `trim=start=` in `-vf` (0 means omit).
    """
    target = max(0, source_us)
    if target <= 0:
        return (0, 0.0)
    coarse = max(0, target - max(0, preroll_us))
    return (coarse, (target - coarse) / 1_000_000)


def _decoder_seek_args(source_us: int, *, preroll_us: int = _DECODER_SEEK_PREROLL_US) -> list[str]:
    """Build ffmpeg argv around `-i` for tests: coarse `-ss`, then `-i`, no fine `-ss`."""
    coarse_us, _fine_s = _decoder_seek_plan(source_us, preroll_us=preroll_us)
    args: list[str] = []
    if coarse_us > 0:
        args.extend(["-ss", f"{coarse_us / 1_000_000:.6f}"])
    args.append("-i")
    return args


def _decoder_video_filter(
    source_us: int,
    fps: int,
    playback_rate: float,
    *,
    frame_time_s: float,
    preroll_us: int = _DECODER_SEEK_PREROLL_US,
) -> str:
    """Resample source presentation intervals onto the requested output grid."""
    frame_us = math.floor(frame_time_s * 1_000_000)
    coarse_us, _ = _decoder_seek_plan(frame_us, preroll_us=preroll_us)
    parts: list[str] = []
    trim_s = max(0, frame_us - coarse_us) / 1_000_000
    if trim_s > 0:
        parts.append(f"trim=start={trim_s:.6f}")
    # Preserve sub-frame phase before setpts; the input time base can be too
    # coarse to distinguish a microsecond before a scene cut from the cut.
    parts.append("settb=expr=1/1000000000")
    # Keep the phase between the containing source frame and the requested
    # in-point. Ceiling PTS onto the output grid holds each frame until its
    # successor really starts, instead of showing future frames early.
    phase_s = source_us / 1_000_000 - frame_time_s
    parts.append(f"setpts=(PTS-STARTPTS-{phase_s:.12f}/TB)/{playback_rate:.8g}")
    # fps needs a successor/EOF timestamp to emit its first sample. A final
    # source frame must still be available when the in-point is near EOF.
    parts.append("tpad=stop_mode=clone:stop_duration=1")
    parts.append(f"fps={fps}:round=up:start_time=0")
    parts.append("format=rgba")
    return ",".join(parts)


class _VideoDecoder:
    def __init__(
        self,
        path: Path,
        source_us: int,
        fps: int,
        canvas_size: tuple[int, int],
        cancel: threading.Event,
        playback_rate: float = 1,
        *,
        local_us: int = 0,
    ) -> None:
        self.width, self.height = _video_dimensions(str(path)) or canvas_size
        self.cancel = cancel
        # Clip-local time of the last frame returned by next()/frame_at().
        self.local_us = local_us
        frame_time_s = float(source_frame_time(path, source_us))
        frame_us = math.floor(frame_time_s * 1_000_000)
        seek_args = _decoder_seek_args(frame_us)
        command = [
            "ffmpeg",
            "-hide_banner",
            "-loglevel",
            "error",
            "-threads",
            "2",
            "-filter_threads",
            "1",
            *seek_args,
            "-an",
            "-vf",
            _decoder_video_filter(
                source_us,
                fps,
                playback_rate,
                frame_time_s=frame_time_s,
            ),
            "-f",
            "rawvideo",
            "-pix_fmt",
            "rgba",
            "pipe:1",
        ]
        input_index = command.index("-i") + 1
        command.insert(input_index, str(path))
        self.diagnostic = TemporaryFile()
        try:
            self.process = subprocess.Popen(
                command,
                stdout=subprocess.PIPE,
                stderr=self.diagnostic,
                start_new_session=True,
            )
        except BaseException:
            self.diagnostic.close()
            raise
        self.last: Image.Image | None = None

    def next(self) -> Image.Image | None:
        assert self.process.stdout is not None
        size = self.width * self.height * 4
        data = _read_exact(self.process.stdout, size, cancel=self.cancel)
        if len(data) == size:
            self.last = Image.frombytes("RGBA", (self.width, self.height), data)
        else:
            returncode = _wait_for_process(self.process, cancel=self.cancel)
            if returncode:
                raise process_failure("视频解码", returncode, self.diagnostic)
            if not self.last or data:
                raise RenderFailure("视频解码未产生完整画面；请检查源素材后重试")
        return self.last.copy() if self.last else None

    def close(self) -> None:
        _terminate_process_group(self.process)
        if self.process.stdout is not None:
            self.process.stdout.close()
        self.diagnostic.close()
        self.last = None


def _decoder_request_action(
    decoder_local_us: int | None,
    requested_local_us: int,
    frame_us: int,
) -> tuple[str, int]:
    """Map a clip-local frame request onto open / hold / advance for a pipe decoder.

    Returns (action, value):
    - ("open", at_us): recreate the decoder so its first frame is at_us
    - ("hold", 0): reuse the last emitted frame
    - ("advance", steps): call next() `steps` times (steps >= 1)
    """
    requested = max(0, requested_local_us)
    step = max(1, frame_us)
    if decoder_local_us is None or requested < decoder_local_us:
        return ("open", requested)
    if requested <= decoder_local_us:
        return ("hold", 0)
    steps = max(1, round((requested - decoder_local_us) / step))
    return ("advance", steps)


def _render_segment(
    document: VideoEditorTimelineDocument,
    asset_paths: dict[str, Path],
    output: Path,
    *,
    preset: str,
    range_start_us: int,
    first_frame: int,
    frame_count: int,
    total_frames: int,
    cancel: threading.Event,
    progress: Callable[[int], None],
    capture_frame: RenderCaptureFrame,
    transparent: bool = False,
) -> None:
    width, height, fps = RENDER_PRESETS[preset]
    canvas_size = (document.settings.width, document.settings.height)
    frame_us = max(1, round(1_000_000 / fps))
    decoders: dict[str, _VideoDecoder] = {}
    image_cache: dict[str, Image.Image] = {}

    def image_for_clip(clip: VideoEditorClip, local_us: int) -> Image.Image | None:
        path = asset_paths.get(clip.asset_id or "")
        if path is None:
            return None
        if clip.kind == "image":
            if clip.id not in image_cache:
                with Image.open(path) as source:
                    image_cache[clip.id] = source.convert("RGBA")
            return image_cache[clip.id].copy()
        if clip.kind == "video":
            requested = max(0, local_us)
            decoder = decoders.get(clip.id)
            action, value = _decoder_request_action(
                None if decoder is None else decoder.local_us,
                requested,
                frame_us,
            )
            if (
                decoder is not None
                and requested == clip.duration_us - 1
                and requested != decoder.local_us
            ):
                # A held seam handle ends one microsecond before the clip boundary.
                # Advancing a whole output frame here can cross that boundary and
                # publish the following shot. Seek once to its containing source PTS.
                action, value = "open", requested
            if action == "open":
                if decoder is not None:
                    decoder.close()
                decoder = _VideoDecoder(
                    path,
                    source_time_us(clip, value),
                    fps,
                    canvas_size,
                    cancel,
                    clip.playback_rate or 1,
                    local_us=value,
                )
                decoders[clip.id] = decoder
                return decoder.next()
            if action == "hold":
                return decoder.last.copy() if decoder and decoder.last else None
            assert decoder is not None
            image: Image.Image | None = None
            for _ in range(value):
                image = decoder.next()
                if image is None:
                    break
                decoder.local_us += frame_us
            # Snap the cursor to the requested time so repeated holds and the next
            # monotonic step stay aligned with evaluator local_us (incl. continuity).
            decoder.local_us = requested
            return image if image is not None else (decoder.last.copy() if decoder.last else None)
        return None

    renderer = TimelineFrameRenderer(
        document,
        FrameSource(
            image_for_clip=image_for_clip,
            font_for_clip=lambda clip: asset_paths.get(clip.font_asset_id or ""),
        ),
        transparent=transparent,
    )
    diagnostic = TemporaryFile()
    try:
        encoder = subprocess.Popen(
            [
                "ffmpeg",
                "-hide_banner",
                "-loglevel",
                "error",
                "-filter_threads",
                "1",
                "-f",
                "rawvideo",
                "-pix_fmt",
                "rgba" if transparent else "rgb24",
                "-s",
                f"{width}x{height}",
                "-r",
                str(fps),
                "-i",
                "pipe:0",
                "-an",
                "-c:v",
                *(
                    ["prores_ks", "-profile:v", "4", "-pix_fmt", "yuva444p10le"]
                    if transparent
                    else [
                        "libx264",
                        "-preset",
                        "medium",
                        "-crf",
                        "18",
                        "-pix_fmt",
                        "yuv420p",
                    ]
                ),
                "-r",
                str(fps),
                "-threads",
                "2",
                "-g",
                str(fps * 2),
                "-video_track_timescale",
                "90000",
                "-y",
                str(output),
            ],
            stdin=subprocess.PIPE,
            stderr=diagnostic,
            start_new_session=True,
        )
    except BaseException:
        diagnostic.close()
        raise
    try:
        assert encoder.stdin is not None
        for offset in range(frame_count):
            if cancel.is_set():
                raise RenderCancelled("渲染已取消")
            frame_number = first_frame + offset
            time_us = range_start_us + round(frame_number * 1_000_000 / fps)
            # Release finished clips before opening the next decoder. Retaining
            # blocked FFmpeg pipes for every past shot grows memory with duration.
            required = {clip.id for clip in frame_clips(document, time_us)}
            for identity in set(decoders) - required:
                decoders.pop(identity).close()
            for identity in set(image_cache) - required:
                image_cache.pop(identity).close()
            frame = renderer.render(time_us)
            frame = frame.crop(
                (
                    capture_frame.x,
                    capture_frame.y,
                    capture_frame.x + capture_frame.width,
                    capture_frame.y + capture_frame.height,
                )
            ).resize((width, height), Image.Resampling.LANCZOS)
            _write_all(encoder.stdin, frame.tobytes(), cancel=cancel)
            if frame_number % max(1, fps // 2) == 0:
                progress(round((frame_number + 1) / max(1, total_frames) * 82))
        encoder.stdin.close()
        return_code = _wait_for_process(encoder, cancel=cancel)
        if return_code:
            raise process_failure("画面编码", return_code, diagnostic)
    except Exception as exc:
        returncode = encoder.poll()
        _terminate_process_group(encoder)
        if cancel.is_set() and not isinstance(exc, RenderCancelled):
            raise RenderCancelled("渲染已取消") from exc
        if isinstance(exc, BrokenPipeError):
            raise process_failure("画面编码", returncode or encoder.returncode, diagnostic) from exc
        raise
    finally:
        if encoder.stdin is not None and not encoder.stdin.closed:
            try:
                encoder.stdin.close()
            except OSError:
                pass
        for decoder in decoders.values():
            decoder.close()
        for image in image_cache.values():
            image.close()
        diagnostic.close()


def _volume_expression(clip: VideoEditorClip, clip_local_start_us: int) -> str:
    keys = sorted(
        (key for key in clip.keyframes if key.property == "volume"), key=lambda key: key.time_us
    )
    if not keys:
        return f"{clip.volume:.6f}"
    values: list[str] = []
    for index, left in enumerate(keys[:-1]):
        right = keys[index + 1]
        start = (left.time_us - clip_local_start_us) / 1_000_000
        stop = (right.time_us - clip_local_start_us) / 1_000_000
        duration = max(0.000001, stop - start)
        expression = f"{left.value}+({right.value - left.value})*(t-{start})/{duration}"
        values.append(f"if(between(t,{start},{stop}),{expression},")
    return "".join(values) + f"{keys[-1].value}" + ")" * len(values)


def _easing_expression(value: str, easing: str) -> str:
    if easing == "ease-in":
        return f"({value})*({value})"
    if easing == "ease-out":
        return f"1-(1-({value}))*(1-({value}))"
    if easing == "ease-in-out":
        return f"({value})*({value})*(3-2*({value}))"
    return value


def _audio_transition_gain_expression(
    document: VideoEditorTimelineDocument,
    clip: VideoEditorClip,
    intersection_start_us: int,
) -> str:
    """Return the clip-edge and audio-seam gain at filter-local time ``t``."""
    gains: list[str] = []
    local_start_s = (intersection_start_us - clip.timeline_start_us) / 1_000_000
    if (
        clip.transition_in
        and clip.transition_in.kind == "audio-crossfade"
        and clip.transition_in.duration_us > 0
    ):
        duration_s = clip.transition_in.duration_us / 1_000_000
        ratio = f"max(0,min(1,(t+{local_start_s:.6f})/{duration_s:.6f}))"
        gains.append(_easing_expression(ratio, clip.transition_in.easing))
    if (
        clip.transition_out
        and clip.transition_out.kind == "audio-crossfade"
        and clip.transition_out.duration_us > 0
    ):
        duration_s = clip.transition_out.duration_us / 1_000_000
        fade_start_s = (clip.duration_us - clip.transition_out.duration_us) / 1_000_000
        ratio = f"max(0,min(1,(t+{local_start_s:.6f}-{fade_start_s:.6f})/{duration_s:.6f}))"
        gains.append(f"1-({_easing_expression(ratio, clip.transition_out.easing)})")

    clips_by_id = {
        item.id: item for track in document.tracks if track.kind == "audio" for item in track.clips
    }
    for transition in document.transitions:
        if transition.kind not in AUDIO_SEAM_KINDS or clip.id not in {
            transition.from_clip_id,
            transition.to_clip_id,
        }:
            continue
        left = clips_by_id.get(transition.from_clip_id)
        right = clips_by_id.get(transition.to_clip_id)
        if left is None or right is None:
            continue
        overlap_start_us = max(left.timeline_start_us, right.timeline_start_us)
        duration_s = transition.duration_us / 1_000_000
        offset_s = (intersection_start_us - overlap_start_us) / 1_000_000
        ratio = f"max(0,min(1,(t+{offset_s:.6f})/{duration_s:.6f}))"
        eased = _easing_expression(ratio, transition.easing)
        incoming = clip.id == transition.to_clip_id
        if transition.kind == "audio-equal-power":
            seam_gain = (
                f"sin(1.570796326795*({eased}))" if incoming else f"cos(1.570796326795*({eased}))"
            )
        elif transition.kind == "audio-dip":
            seam_gain = f"max(0,2*({eased})-1)" if incoming else f"max(0,1-2*({eased}))"
        else:
            seam_gain = eased if incoming else f"1-({eased})"
        window_start_s = (overlap_start_us - intersection_start_us) / 1_000_000
        window_end_s = window_start_s + duration_s
        gains.append(f"if(between(t,{window_start_s:.6f},{window_end_s:.6f}),{seam_gain},1)")
    return "*".join(f"({gain})" for gain in gains) or "1"


def _audio_sweep_filters(
    document: VideoEditorTimelineDocument,
    clip: VideoEditorClip,
    intersection_start_us: int,
    intersection_end_us: int,
) -> list[str]:
    clips = {item.id: item for track in document.tracks for item in track.clips}
    clip_index = next(index for index, clip_id in enumerate(clips) if clip_id == clip.id)
    filters: list[str] = []
    for index, transition in enumerate(document.transitions):
        if transition.kind != "audio-filter-sweep" or clip.id not in {
            transition.from_clip_id,
            transition.to_clip_id,
        }:
            continue
        left = clips.get(transition.from_clip_id)
        right = clips.get(transition.to_clip_id)
        if left is None or right is None:
            continue
        overlap_start = right.timeline_start_us
        overlap_end = min(
            left.timeline_start_us + left.duration_us, right.timeline_start_us + right.duration_us
        )
        window_start = max(intersection_start_us, overlap_start)
        window_end = min(intersection_end_us, overlap_end)
        if window_end <= window_start:
            continue
        incoming = clip.id == transition.to_clip_id
        filter_name = "highpass" if incoming else "lowpass"
        instance = f"seam{index}_{clip_index}"
        start_s = (window_start - intersection_start_us) / 1_000_000
        end_s = (window_end - intersection_start_us) / 1_000_000
        commands: list[str] = []
        for step in range(33):
            time_us = overlap_start + round(transition.duration_us * step / 32)
            if time_us < window_start or time_us > window_end:
                continue
            at_s = (time_us - intersection_start_us) / 1_000_000
            progress = eased_progress(step / 32, transition.easing)
            frequency = sweep_frequency(progress, incoming=incoming)
            commands.append(f"{at_s:.6f} {filter_name}@{instance} f {frequency:.3f}")
        initial_progress = eased_progress(
            (window_start - overlap_start) / transition.duration_us, transition.easing
        )
        initial_frequency = sweep_frequency(initial_progress, incoming=incoming)
        if commands:
            filters.append(f"asendcmd=c='{';'.join(commands)}'")
        filters.append(
            f"{filter_name}@{instance}=f={initial_frequency:.3f}:p=2:enable='between(t,{start_s:.6f},{end_s:.6f})'"
        )
    return filters


def _mux_audio(
    document: VideoEditorTimelineDocument,
    asset_paths: dict[str, Path],
    video_path: Path,
    output_path: Path,
    *,
    start_us: int,
    end_us: int,
    cancel: threading.Event,
) -> None:
    duration = (end_us - start_us) / 1_000_000
    audio_clips = [
        clip
        for track in document.tracks
        if track.kind in {"audio", "mixed"} and not track.muted
        for clip in track.clips
        if clip.timeline_start_us < end_us
        and clip.timeline_start_us + clip.duration_us > start_us
        and clip.asset_id in asset_paths
        and not clip.muted
        and (track.kind == "audio" or clip.kind == "video")
        and _has_audio_stream(str(asset_paths[clip.asset_id or ""]))
    ]
    args = [
        "ffmpeg",
        "-hide_banner",
        "-loglevel",
        "error",
        "-filter_complex_threads",
        "1",
        "-threads",
        "2",
        "-i",
        str(video_path),
    ]
    filters: list[str] = []
    labels: list[str] = []
    for index, clip in enumerate(audio_clips, start=1):
        intersection_start = max(start_us, clip.timeline_start_us)
        intersection_end = min(end_us, clip.timeline_start_us + clip.duration_us)
        source_start = source_time_us(clip, intersection_start - clip.timeline_start_us)
        clip_duration = (intersection_end - intersection_start) / 1_000_000
        playback_rate = clip.playback_rate or 1
        source_duration = clip_duration * playback_rate
        input_args = [
            "-threads",
            "2",
            *(["-stream_loop", "-1"] if clip.source_loop else []),
            "-ss",
            f"{source_start / 1_000_000:.6f}",
            "-t",
            f"{source_duration:.6f}",
            "-i",
            str(asset_paths[clip.asset_id or ""]),
        ]
        args.extend(input_args)
        delay_ms = round((intersection_start - start_us) / 1000)
        volume = _volume_expression(clip, intersection_start - clip.timeline_start_us)
        transition_gain = _audio_transition_gain_expression(document, clip, intersection_start)
        chain = [
            f"[{index}:a]atrim=start=0:end={source_duration:.6f}",
            "asetpts=PTS-STARTPTS",
            *audio_speed_filters(playback_rate),
            "aresample=48000",
            *_audio_sweep_filters(document, clip, intersection_start, intersection_end),
            f"volume='({volume})*({transition_gain})':eval=frame",
        ]
        chain.append(f"adelay={delay_ms}:all=1[a{index}]")
        filters.append(",".join(chain))
        labels.append(f"[a{index}]")
    if labels:
        filters.append(
            f"{''.join(labels)}amix=inputs={len(labels)}:normalize=0:duration=longest,"
            f"atrim=start=0:end={duration:.6f},asetpts=PTS-STARTPTS[aout]"
        )
        args.extend(["-filter_complex", ";".join(filters), "-map", "0:v:0", "-map", "[aout]"])
    else:
        args.extend(
            [
                "-f",
                "lavfi",
                "-t",
                f"{duration:.6f}",
                "-i",
                "anullsrc=r=48000:cl=stereo",
                "-map",
                "0:v:0",
                "-map",
                "1:a:0",
            ]
        )
    args.extend(
        [
            "-c:v",
            "copy",
            "-c:a",
            "aac",
            "-threads",
            "2",
            "-ar",
            "48000",
            "-b:a",
            "192k",
            "-t",
            f"{duration:.6f}",
            "-movflags",
            "+faststart",
            "-y",
            str(output_path),
        ]
    )
    _run(args, cancel=cancel)


def render_document(
    document: VideoEditorTimelineDocument,
    asset_paths: dict[str, Path],
    output_path: Path,
    *,
    preset: str,
    start_us: int,
    end_us: int,
    cancel: threading.Event,
    progress: Callable[[int], None],
    capture_frame: RenderCaptureFrame = RenderCaptureFrame(),
    transparent: bool = False,
) -> None:
    _width, _height, fps = RENDER_PRESETS[preset]
    # An intermediate asset must cover even a partial final frame so the original
    # microsecond timeline duration never exceeds its source duration.
    total_frames = (
        ((end_us - start_us) * fps + 999_999) // 1_000_000
        if transparent
        else round((end_us - start_us) / 1_000_000 * fps)
    )
    with TemporaryDirectory(dir=output_path.parent, prefix="video-editor-render-") as temp:
        root = Path(temp)
        # One continuous encode: internal 30s chunk+concat restarted decoders with
        # input-side -ss, which jumped back ~1 GOP at each boundary (e.g. 2:00).
        silent_video = root / ("picture.mov" if transparent else "picture.mp4")
        _render_segment(
            document,
            asset_paths,
            silent_video,
            preset=preset,
            range_start_us=start_us,
            first_frame=0,
            frame_count=total_frames,
            total_frames=total_frames,
            cancel=cancel,
            progress=progress,
            capture_frame=capture_frame,
            transparent=transparent,
        )
        progress(88)
        _mux_audio(
            document,
            asset_paths,
            silent_video,
            output_path,
            start_us=start_us,
            end_us=end_us,
            cancel=cancel,
        )
        progress(96)


def render_plan(
    plan: RenderPlan,
    output_path: Path,
    *,
    preset: str,
    start_us: int,
    end_us: int,
    cancel: threading.Event,
    progress: Callable[[int], None],
) -> None:
    render_document(
        plan.document,
        plan.asset_paths,
        output_path,
        preset=preset,
        start_us=start_us,
        end_us=end_us,
        cancel=cancel,
        progress=progress,
        capture_frame=plan.capture_frame,
    )
