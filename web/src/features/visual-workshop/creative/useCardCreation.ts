import { useLayoutEffect, useRef, useState } from "react";
import { apiErrorMessage } from "@platform/api/errors";
import type { Card, LibraryCardKind } from "./api";
import { useCardCreationOperations } from "./useCardCreationOperations";

export function useCardCreation(
  kind: LibraryCardKind,
  label: string,
  onOpen: (id: string) => void,
  onCreated?: (card: Card) => Promise<void>,
  { project, readOnly = false }: { project?: string; readOnly?: boolean } = {},
) {
  const [error, setError] = useState("");
  const [unlinked, setUnlinked] = useState<Card>();
  const retryCard = useRef<Card | undefined>(undefined);
  const { run, busy, scope } = useCardCreationOperations(
    project,
    setError,
    kind,
    readOnly,
  );
  useLayoutEffect(() => {
    retryCard.current = undefined;
    setUnlinked(undefined);
    setError("");
  }, [scope]);

  async function attach(card: Card, current: () => boolean) {
    if (!current()) return;
    try {
      await onCreated?.(card);
    } catch (failure) {
      if (!current()) return;
      retryCard.current = card;
      setUnlinked(card);
      setError(`设定卡已创建，添加到项目失败：${apiErrorMessage(failure)}`);
    }
  }

  return {
    busy,
    error,
    canRetry: Boolean(unlinked),
    add: (parent?: Card) =>
      run(async (create, current) => {
        retryCard.current = undefined;
        setUnlinked(undefined);
        const source = parent?.source;
        const next = await create({
          kind: parent?.kind ?? kind,
          title: parent
            ? `${parent.title.slice(0, 110)} · 变体`
            : `新建${label}`,
          // A refresh can return the same ScriptSource in a different key order.
          source: source && {
            scene_id: source.scene_id,
            revision: source.revision,
          },
          parent_id: parent?.id,
          parent_asset_id: parent?.adopted_asset_id,
        });
        if (!current()) return;
        onOpen(next.id);
        await attach(next, current);
      }),
    async retry() {
      if (unlinked && retryCard.current === unlinked)
        await run(async (_, current) => {
          retryCard.current = undefined;
          setUnlinked(undefined);
          await attach(unlinked, current);
        });
    },
  };
}
