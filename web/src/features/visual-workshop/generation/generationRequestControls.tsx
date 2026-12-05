export function GenerationRequestControls({ pending, busy, recover, allowNew }: {
  pending: boolean; busy: boolean; recover: () => void; allowNew: () => void;
}) {
  if (!pending) return null;
  return <div role="group" aria-label="核对原生成请求">
    <button type="button" disabled={busy} onClick={recover}>核对原请求</button>
    <button type="button" disabled={busy} onClick={allowNew}>允许另发新生成（旧请求可能仍执行）</button>
  </div>;
}
