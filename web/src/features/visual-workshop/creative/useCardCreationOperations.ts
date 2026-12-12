import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ApiError, apiErrorMessage } from "@platform/api/errors";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";
import {
  cardsKey,
  createCard,
  type Card,
  type CardData,
  type LibraryCardKind,
} from "./api";

type CreationScope = {
  pending: Map<string, string>;
  working: boolean;
};

export function useCardCreationOperations(
  project: string | undefined,
  report: (message: string) => void,
  libraryKind?: LibraryCardKind,
  readOnly = false,
) {
  const client = useQueryClient();
  const owner = useAccountId();
  const writable = useAccountPermission("content.write");
  const [busy, setBusy] = useState(false);
  // Even A → B → A gets a new scope. No automatic replay of uncertain writes.
  const scope = useMemo<CreationScope>(
    () => ({ pending: new Map(), working: false }),
    [client, owner, project, libraryKind, writable, readOnly],
  );
  const active = useRef<CreationScope | null>(null);
  useLayoutEffect(() => {
    active.current = owner && writable && !readOnly ? scope : null;
    setBusy(false);
    return () => {
      active.current = null;
    };
  }, [scope, owner, writable, readOnly]);
  const current = () => active.current === scope;

  async function create(value: CardData, target?: string) {
    if (!current()) throw new Error("设定卡创建上下文已变更");
    // The library editor may be embedded in a project, but writes to the library.
    if (!libraryKind && !project) throw new Error("请选择项目后再创建设定卡");
    const destination = libraryKind ? undefined : project;
    const key = JSON.stringify([target, value]);
    const operation = scope.pending.get(key) ?? crypto.randomUUID();
    let next: Card;
    try {
      next = await createCard(destination, value, operation);
      if (
        typeof next?.id !== "string" ||
        !next.id.trim() ||
        next.kind !== value.kind ||
        !Number.isInteger(next.revision) ||
        next.revision < 0
      )
        throw new Error("未收到有效的设定卡回执");
    } catch (failure) {
      if (
        failure instanceof ApiError &&
        failure.status >= 400 &&
        failure.status < 500 &&
        failure.status !== 408
      )
        throw failure;
      scope.pending.set(key, operation);
      throw new Error(
        "设定卡创建结果未确认，请先核对设定库。再次提交相同内容将使用原操作标识。",
      );
    }
    scope.pending.delete(key);
    if (current()) {
      // A refresh may already have returned a newer revision after a lost reply.
      client.setQueryData<Card[]>(cardsKey, (old = []) =>
        old.some((item) => item.id === next.id) ? old : [...old, next],
      );
    }
    return next;
  }

  async function run(
    action: (
      createCard: typeof create,
      current: () => boolean,
    ) => Promise<void>,
  ) {
    if (!current() || scope.working) return;
    scope.working = true;
    setBusy(true);
    report("");
    try {
      await action(create, current);
    } catch (failure) {
      if (current()) report(apiErrorMessage(failure));
    } finally {
      scope.working = false;
      if (current()) setBusy(false);
    }
  }
  return { run, busy, scope };
}
