import { useEffect, useRef, useState } from "react";
import { Download, Pause, Play, Volume2, VolumeX } from "lucide-react";
import "./audio-output-player.css";

export function audioTime(seconds: number) {
  const value = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0;
  return `${Math.floor(value / 60)}:${String(value % 60).padStart(2, "0")}`;
}

/** Peaks come from the output itself; no decorative or invented waveform. */
export function audioPeaks(channels: Float32Array[], count = 80) {
  if (!channels.length || !channels[0].length) return [];
  const length = channels[0].length;
  const peaks = Array.from({ length: count }, (_, index) => {
    const start = Math.floor(index * length / count);
    const end = Math.max(start + 1, Math.floor((index + 1) * length / count));
    const stride = Math.max(1, Math.floor((end - start) / 500));
    let peak = 0;
    for (const channel of channels)
      for (let sample = start; sample < end; sample += stride)
        peak = Math.max(peak, Math.abs(channel[sample] ?? 0));
    return peak;
  });
  const maximum = Math.max(...peaks);
  return maximum ? peaks.map(peak => peak / maximum) : peaks;
}

export function AudioOutputPlayer({ src, title = "音频输出" }: { src: string; title?: string }) {
  const media = useRef<HTMLAudioElement>(null);
  const [playing, setPlaying] = useState(false);
  const [muted, setMuted] = useState(false);
  const [duration, setDuration] = useState(0);
  const [time, setTime] = useState(0);
  const [peaks, setPeaks] = useState<number[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    setPlaying(false); setTime(0); setDuration(0); setPeaks([]); setError("");
    const abort = new AbortController();
    let context: AudioContext | undefined;
    void (async () => {
      try {
        if (typeof AudioContext === "undefined") return;
        const data = await fetch(src, { signal: abort.signal }).then(response => response.arrayBuffer());
        if (abort.signal.aborted) return;
        context = new AudioContext();
        const audio = await context.decodeAudioData(data);
        if (!abort.signal.aborted) {
          setPeaks(audioPeaks(Array.from({ length: audio.numberOfChannels }, (_, channel) => audio.getChannelData(channel))));
        }
      } catch { /* Seeking and playback remain available if waveform decoding fails. */ }
      finally { if (context && context.state !== "closed") void context.close().catch(() => {}); }
    })();
    return () => { abort.abort(); if (context && context.state !== "closed") void context.close().catch(() => {}); };
  }, [src]);
  const fraction = duration > 0 ? Math.min(1, time / duration) : 0;
  const togglePlayback = async () => {
    const audio = media.current;
    if (!audio) return;
    setError("");
    if (!audio.paused) { audio.pause(); return; }
    try { await audio.play(); }
    catch { setError("音频暂时无法播放，请重试。"); }
  };
  return (
    <section className="audio-output-player" aria-label="音频输出播放器">
      <audio ref={media} src={src} preload="metadata" muted={muted}
        onLoadedMetadata={event => setDuration(Number.isFinite(event.currentTarget.duration) ? event.currentTarget.duration : 0)}
        onDurationChange={event => setDuration(Number.isFinite(event.currentTarget.duration) ? event.currentTarget.duration : 0)}
        onTimeUpdate={event => setTime(event.currentTarget.currentTime)} onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)} onEnded={() => setPlaying(false)} onError={() => { setPlaying(false); setError("音频不可播放，请重新选择输出版本。"); }} />
      <header>
        <strong title={title}>{title}</strong>
        <a href={src} download={title} aria-label="下载音频" title="下载音频"><Download aria-hidden /></a>
        <button type="button" aria-label={muted ? "取消静音" : "静音"} aria-pressed={muted} onClick={() => setMuted(!muted)}>{muted ? <VolumeX aria-hidden /> : <Volume2 aria-hidden />}</button>
      </header>
      <div className="audio-output-transport">
        <button type="button" className="audio-output-play" aria-label={playing ? "暂停音频" : "播放音频"} onClick={() => void togglePlayback()}>{playing ? <Pause aria-hidden /> : <Play aria-hidden />}</button>
        <div className="audio-output-seek">
          <div className={`audio-output-waveform${peaks.length ? "" : " is-unavailable"}`} aria-hidden>
            {peaks.length ? peaks.map((peak, index) => <i key={index} data-played={index / peaks.length <= fraction || undefined} style={{ height: `${Math.max(3, peak * 100)}%` }} />) : <span />}
          </div>
          <input type="range" aria-label="音频播放进度" min={0} max={duration || 1} step={0.1} value={Math.min(time, duration || 1)} disabled={!duration}
            onChange={event => { const value = Number(event.target.value); if (media.current) media.current.currentTime = value; setTime(value); }} />
        </div>
      </div>
      <output className="audio-output-time" aria-label="播放时间">{audioTime(time)} / {audioTime(duration)}</output>
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
