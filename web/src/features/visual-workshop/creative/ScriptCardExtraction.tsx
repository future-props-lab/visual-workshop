import { useBackdropDismiss } from "@fpl/controls";
import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { apiErrorMessage } from "@platform/api/errors";
import {
  useAccountPermission,
  useAccountId,
} from "@platform/auth/AccountAccess";
import { cardsKey, createCard, listCards, type ScriptSeed } from "./api";
import { extractCards, scriptText } from "./scriptAnalysis";
import { ScriptAnalysisControls } from "./ScriptAnalysisControls";

const cardNames = {
  character: "角色卡",
  scene: "场景卡",
  prop: "道具卡",
};

type ExtractionProps = {
  project: string;
  seed: ScriptSeed;
  onClose: () => void;
};
export function ScriptCardExtraction(props: ExtractionProps) {
  const owner = useAccountId();
  const allowed = useAccountPermission("models.use");
  const { project, seed } = props;
  return (
    <ExtractionDialog
      key={JSON.stringify([
        owner,
        allowed,
        project,
        seed.scene.id,
        seed.source.revision,
      ])}
      {...props}
    />
  );
}

function ExtractionDialog({ project, seed, onClose }: ExtractionProps) {
  const client = useQueryClient();
  const writable = useAccountPermission("content.write");
  const modal = useRef<HTMLDialogElement>(null);
  const [drafts, setDrafts] = useState<ReturnType<typeof extractCards>>([]);
  const [checked, setChecked] = useState<Set<number>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    const element = modal.current;
    const opener = document.activeElement;
    element?.showModal();
    return () => {
      element?.close();
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus();
    };
  }, []);
  const backdrop = useBackdropDismiss(() => {
    if (!busy) onClose();
  });
  return (
    <dialog
      ref={modal}
      {...backdrop}
      className="creative-dialog"
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onClose();
      }}
    >
      <header className="creative-toolbar">
        <strong>从「{seed.scene.title}」提取设定</strong>
        <button
          type="button"
          className="creative-quiet"
          disabled={busy}
          onClick={onClose}
        >
          关闭
        </button>
      </header>
      <div className="creative-dialog-body">
        <div className="creative-inline">
          <ScriptAnalysisControls
            purpose="cards"
            project={project}
            scene={seed.scene.id}
            revision={seed.source.revision}
            source={scriptText(seed.scene, seed.context)}
            disabled={busy || !writable}
            onBusy={setBusy}
            onBegin={() => {
              setDrafts([]);
              setChecked(new Set());
              setError("");
            }}
            onResult={async (analysis, signal) => {
              const items = extractCards(analysis);
              const records = await listCards(signal);
              signal.throwIfAborted();
              const existing = new Set(
                records
                  .filter((card) => !card.archived)
                  .map((card) => `${card.kind}:${card.title}`),
              );
              const next = items.filter(
                (item) => !existing.has(`${item.kind}:${item.name}`),
              );
              setDrafts(next);
              setChecked(new Set(next.map((_, index) => index)));
              if (!next.length) setError("本分镜没有新的设定可添加。");
            }}
          />
        </div>
        {drafts.map((entry, index) => (
          <label
            key={`${entry.kind}:${entry.name}`}
            className="creative-choice"
          >
            <input
              type="checkbox"
              disabled={busy}
              checked={checked.has(index)}
              onChange={(event) => {
                const next = new Set(checked);
                if (event.target.checked) next.add(index);
                else next.delete(index);
                setChecked(next);
              }}
            />
            <span>
              <strong>{entry.name}</strong>
              <small>
                {cardNames[entry.kind]} · {entry.quote}
              </small>
            </span>
          </label>
        ))}
        {error && <p role="alert">{error}</p>}
      </div>
      <footer className="creative-toolbar">
        <button
          className="creative-primary"
          disabled={!writable || !checked.size || busy}
          onClick={async () => {
            setBusy(true);
            setError("");
            const remaining = new Set(checked);
            try {
              for (const index of checked) {
                const entry = drafts[index];
                await createCard(project, {
                  kind: entry.kind,
                  title: entry.name,
                  source: seed.source,
                });
                remaining.delete(index);
              }
              onClose();
            } catch (failure) {
              setChecked(remaining);
              setError(apiErrorMessage(failure));
            } finally {
              await client.invalidateQueries({ queryKey: cardsKey });
              setBusy(false);
            }
          }}
        >
          添加到设定卡
        </button>
      </footer>
    </dialog>
  );
}
