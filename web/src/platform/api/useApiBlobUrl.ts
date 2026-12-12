import { useEffect, useRef, useState } from "react";
import type { TransferProgress } from "@fpl/transfer";
import { fetchApiBlob } from "@platform/api/client";

export type ApiBlobUrlState = {
  url: string;
  loading: boolean;
  error: Error | null;
  mimeType?: string;
  progress?: TransferProgress;
};

const EMPTY_STATE: ApiBlobUrlState = {
  url: "",
  loading: false,
  error: null,
  mimeType: "",
};

export function useApiBlobUrl(
  path: string | null | undefined,
  fallbackMimeType?: string,
): ApiBlobUrlState {
  const requestId = useRef(0);
  const [readyEpoch, setReadyEpoch] = useState(0);
  const readiness = useRef(0);
  const [record, setRecord] = useState<{
    path: string | null | undefined;
    fallbackMimeType?: string;
    value: ApiBlobUrlState;
  }>({ path: null, value: EMPTY_STATE });

  const latest = useRef(record.value);
  latest.current = record.value;
  useEffect(() => {
    const retryFailedRead = () => {
      // A completed source update retries failed reads only. Healthy audio/video
      // keep their object URLs and playback position; no writes are repeated.
      const generation = ++readiness.current;
      if (latest.current.error) setReadyEpoch(generation);
    };
    window.addEventListener("fpl:media-source-ready", retryFailedRead);
    return () => window.removeEventListener("fpl:media-source-ready", retryFailedRead);
  }, []);

  useEffect(() => {
    const currentRequest = ++requestId.current;
    const startedReadiness = readiness.current;
    const setState = (value: ApiBlobUrlState) =>
      setRecord({ path, fallbackMimeType, value });
    if (!path) {
      setState(EMPTY_STATE);
      return;
    }

    const controller = new AbortController();
    let objectUrl = "";
    setState({ url: "", loading: true, error: null, mimeType: "" });
    void fetchApiBlob(path, {
      signal: controller.signal,
      onProgress: (progress) => {
        if (!controller.signal.aborted && requestId.current === currentRequest)
          setRecord((current) => ({
            path,
            fallbackMimeType,
            value: { ...current.value, progress },
          }));
      },
    })
      .then((blob) => {
        if (controller.signal.aborted || requestId.current !== currentRequest)
          return;
        const media =
          fallbackMimeType &&
          (!blob.type || blob.type === "application/octet-stream")
            ? blob.slice(0, blob.size, fallbackMimeType)
            : blob;
        objectUrl = URL.createObjectURL(media);
        setState({
          url: objectUrl,
          loading: false,
          error: null,
          mimeType: media.type,
        });
      })
      .catch((caught: unknown) => {
        if (controller.signal.aborted || requestId.current !== currentRequest)
          return;
        // A failure may settle after the readiness event. Retry that old
        // request once in the newly confirmed generation, never in a loop.
        if (readiness.current !== startedReadiness) {
          setReadyEpoch(readiness.current);
          return;
        }
        setState({
          url: "",
          loading: false,
          error: caught instanceof Error ? caught : new Error("文件读取失败"),
          mimeType: "",
        });
      });

    return () => {
      controller.abort();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [path, fallbackMimeType, readyEpoch]);

  return record.path === path && record.fallbackMimeType === fallbackMimeType
    ? record.value
    : { ...EMPTY_STATE, loading: Boolean(path) };
}
