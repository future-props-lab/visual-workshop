import {useEditorSave} from '@fpl/core-ui/lifecycle';
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "@platform/api/client";
import {
  registerReferenceImage as registerImage,
  type ReferenceImageInput,
  type ReferenceImageResult,
} from "../creative/api";
import {
  putVisualCanvas,
  type VisualCanvasDocument,
  type VisualCanvasEdge,
  type VisualCanvasGroup,
  type VisualCanvasNode,
  type VisualCanvasGenerationDraft,
} from "@features/visual-workshop/api";

type CanvasSnapshot = {
  nodes: VisualCanvasNode[];
  edges: VisualCanvasEdge[];
  groups?: VisualCanvasGroup[];
};

function snapshotSignature(snapshot: CanvasSnapshot) {
  return JSON.stringify(snapshot);
}

export function useCanvasPersistence(
  projectId: string,
  loaded: VisualCanvasDocument | undefined,
) {
  const revisionRef = useRef(0);
  const nodesRef = useRef<VisualCanvasNode[]>([]);
  const edgesRef = useRef<VisualCanvasEdge[]>([]);
  const metadataWritten = useRef(false);
  const groupsRef = useRef<VisualCanvasGroup[]>([]);
  const projectCardIdsRef = useRef<string[]>([]);
  const registrationVersion = useRef(0);
  const registeredCards = useRef(new Map<string, number>());
  const [groups, setGroups] = useState<VisualCanvasGroup[]>([]);
  const [projectCardIds, setProjectCardIds] = useState<string[]>([]);
  const applyCanvasMetadata = useCallback((document: VisualCanvasDocument) => {
    groupsRef.current = document.groups ?? [];
    projectCardIdsRef.current = document.project_card_ids ?? [];
    setGroups(groupsRef.current);
    setProjectCardIds(projectCardIdsRef.current);
    metadataWritten.current = Boolean(
      groupsRef.current.length || projectCardIdsRef.current.length,
    );
  }, []);
  const conflictRef = useRef(false);
  const saveFailureRef = useRef("");
  const retryableSaveFailure = useRef(false);
  const saveQueue = useRef(Promise.resolve());
  const pendingSaves = useRef(0);
  const autoSave = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const historyPast = useRef<CanvasSnapshot[]>([]);
  const historyFuture = useRef<CanvasSnapshot[]>([]);
  const initialized = useRef(false);
  const [nodes, setNodes] = useState<VisualCanvasNode[]>([]);
  const [edges, setEdges] = useState<VisualCanvasEdge[]>([]);
  const [saveState, setSaveState] = useState<
    "saved" | "saving" | "error" | "conflict"
  >("saved");
  const [saveMessage, setSaveMessage] = useState("");
  const [saveErrorCode, setSaveErrorCode] = useState<string>();
  const [conflict, setConflict] = useState<VisualCanvasDocument>();
  const conflictSnapshot = useRef<VisualCanvasDocument | undefined>(undefined);

  const registerConflict = useCallback((snapshot: VisualCanvasDocument) => {
    if (snapshot.revision < revisionRef.current) return false;
    conflictRef.current = true;
    // Polling and save receipts can arrive out of order. Keep the newest known
    // server version until the user explicitly chooses how to resolve it.
    if (
      !conflictSnapshot.current ||
      snapshot.revision > conflictSnapshot.current.revision
    ) {
      conflictSnapshot.current = snapshot;
      setConflict(snapshot);
    }
    setSaveState("conflict");
    return true;
  }, []);

  const applyServerCanvas = useCallback(
    (loaded: VisualCanvasDocument) => {
      if (
        initialized.current &&
        loaded.revision <=
          Math.max(
            revisionRef.current,
            conflictSnapshot.current?.revision ?? -1,
          )
      )
        return;
      const externalRevision =
        initialized.current && loaded.revision !== revisionRef.current;
      if (
        externalRevision &&
        (autoSave.current ||
          pendingSaves.current > 0 ||
          conflictRef.current ||
          saveFailureRef.current)
      ) {
        registerConflict(loaded);
        return;
      }
      nodesRef.current = loaded.nodes;
      edgesRef.current = loaded.edges;
      revisionRef.current = loaded.revision;
      setNodes(loaded.nodes);
      setEdges(loaded.edges);
      applyCanvasMetadata(loaded);
      if (!initialized.current || externalRevision) {
        historyPast.current = [];
        historyFuture.current = [];
      }
      initialized.current = true;
    },
    [applyCanvasMetadata, registerConflict],
  );
  useEffect(() => {
    if (loaded) applyServerCanvas(loaded);
  }, [loaded, applyServerCanvas]);
  useEffect(() => {
    nodesRef.current = nodes;
  }, [nodes]);
  useEffect(() => {
    edgesRef.current = edges;
  }, [edges]);
  useEffect(
    () => () => {
      if (autoSave.current) clearTimeout(autoSave.current);
    },
    [],
  );

  const enqueueSave = useCallback(
    (snapshot: VisualCanvasNode[], edgeSnapshot = edgesRef.current) => {
      const nodeCopy = structuredClone(snapshot);
      const edgeCopy = structuredClone(edgeSnapshot);
      const ids = new Set(snapshot.map((node) => node.id));
      const pendingGroups = groupsRef.current;
      const groupCopy = pendingGroups
        .map((group) => ({
          ...group,
          node_ids: group.node_ids.filter((id) => ids.has(id)),
        }))
        .filter((group) => group.node_ids.length >= 2);
      const cardCopy = [...projectCardIdsRef.current];
      const cardRegistrationVersion = registrationVersion.current;
      const includeMetadata =
        metadataWritten.current || Boolean(groupCopy.length || cardCopy.length);
      metadataWritten.current = includeMetadata;
      pendingSaves.current += 1;
      saveQueue.current = saveQueue.current.then(async () => {
        if (conflictRef.current) {
          pendingSaves.current -= 1;
          return;
        }
        setSaveState("saving");
        setSaveMessage("");
        setSaveErrorCode(undefined);
        saveFailureRef.current = "";
        retryableSaveFailure.current = false;
        try {
          const updated = includeMetadata
            ? await putVisualCanvas(
                projectId,
                nodeCopy,
                revisionRef.current,
                edgeCopy,
                undefined,
                groupCopy,
                [
                  ...new Set([
                    ...cardCopy,
                    ...[...registeredCards.current]
                      .filter(
                        ([, version]) => version > cardRegistrationVersion,
                      )
                      .map(([id]) => id),
                  ]),
                ],
              )
            : await putVisualCanvas(
                projectId,
                nodeCopy,
                revisionRef.current,
                edgeCopy,
              );
          revisionRef.current = Math.max(revisionRef.current, updated.revision);
          if (conflictRef.current) {
            registerConflict(updated);
            return;
          }
          if (JSON.stringify(nodesRef.current) === JSON.stringify(nodeCopy)) {
            nodesRef.current = updated.nodes;
            setNodes(updated.nodes);
          }
          if (
            JSON.stringify(nodesRef.current.map(({ id }) => id)) ===
              JSON.stringify(nodeCopy.map(({ id }) => id)) &&
            groupsRef.current === pendingGroups
          ) {
            groupsRef.current = updated.groups ?? [];
            setGroups(groupsRef.current);
          }
          setSaveState("saved");
        } catch (error) {
          if (error instanceof ApiError && error.status === 409) {
            const current = error.problem.current as
              VisualCanvasDocument | undefined;
            if (current && registerConflict(current)) return;
          }
          setSaveState(conflictRef.current ? "conflict" : "error");
          const message =
            error instanceof Error ? error.message : "画布保存失败";
          saveFailureRef.current = message;
          retryableSaveFailure.current = error instanceof TypeError ||
            (error instanceof ApiError && error.status >= 500);
          setSaveMessage(message);
          setSaveErrorCode(error instanceof ApiError ? error.problem.code : undefined);
        } finally {
          pendingSaves.current -= 1;
        }
      });
    },
    [projectId, registerConflict],
  );

  const recordHistory = useCallback((snapshot: CanvasSnapshot) => {
    snapshot = { ...snapshot, groups: snapshot.groups ?? groupsRef.current };
    const past = historyPast.current;
    const previous = past[past.length - 1];
    if (previous && snapshotSignature(previous) === snapshotSignature(snapshot))
      return;
    past.push(structuredClone(snapshot));
    if (past.length > 100) past.shift();
    historyFuture.current = [];
  }, []);

  const clearHistory = useCallback(() => {
    historyPast.current = [];
    historyFuture.current = [];
  }, []);

  const applyHistorySnapshot = useCallback(
    (snapshot: CanvasSnapshot) => {
      if (autoSave.current) {
        clearTimeout(autoSave.current);
        autoSave.current = undefined;
      }
      const nodesCopy = structuredClone(snapshot.nodes);
      const edgesCopy = structuredClone(snapshot.edges);
      nodesRef.current = nodesCopy;
      edgesRef.current = edgesCopy;
      setNodes(nodesCopy);
      setEdges(edgesCopy);
      groupsRef.current = structuredClone(snapshot.groups ?? []);
      setGroups(groupsRef.current);
      enqueueSave(nodesCopy, edgesCopy);
    },
    [enqueueSave],
  );

  const undo = useCallback(() => {
    const target = historyPast.current.pop();
    if (!target) return false;
    historyFuture.current.push({
      nodes: structuredClone(nodesRef.current),
      edges: structuredClone(edgesRef.current),
      groups: structuredClone(groupsRef.current),
    });
    applyHistorySnapshot(target);
    return true;
  }, [applyHistorySnapshot]);

  const redo = useCallback(() => {
    const target = historyFuture.current.pop();
    if (!target) return false;
    historyPast.current.push({
      nodes: structuredClone(nodesRef.current),
      edges: structuredClone(edgesRef.current),
      groups: structuredClone(groupsRef.current),
    });
    applyHistorySnapshot(target);
    return true;
  }, [applyHistorySnapshot]);

  const prepareCanvasForAgent = useCallback(async () => {
    // An explicit save/close retry may recover a transport failure. Reuse the
    // current draft and original CAS revision; conflicts/validation still block.
    if (saveFailureRef.current && retryableSaveFailure.current &&
        !conflictRef.current && !pendingSaves.current && !autoSave.current)
      enqueueSave(nodesRef.current);
    // Include saves scheduled while an earlier request is still in flight.
    for (;;) {
      if (autoSave.current) {
        clearTimeout(autoSave.current);
        autoSave.current = undefined;
        enqueueSave(nodesRef.current);
      }
      const queued = saveQueue.current;
      await queued;
      if (queued === saveQueue.current && !autoSave.current) break;
    }
    if (conflictRef.current)
      throw new Error("画布存在保存冲突，请先选择要使用的版本");
    if (saveFailureRef.current)
      throw new Error(`画布尚未保存：${saveFailureRef.current}`);
    return revisionRef.current;
  }, [enqueueSave]);

  useEditorSave(async () => {
    if (!initialized.current) throw new Error('画布仍在加载，请稍后重试。');
    return prepareCanvasForAgent();
  });

  const scheduleSave = useCallback(
    (immediate: boolean) => {
      if (autoSave.current) clearTimeout(autoSave.current);
      autoSave.current = undefined;
      if (immediate) enqueueSave(nodesRef.current, edgesRef.current);
      else {
        if (!conflictRef.current) setSaveState("saving");
        autoSave.current = setTimeout(() => {
          autoSave.current = undefined;
          enqueueSave(nodesRef.current, edgesRef.current);
        }, 650);
      }
    },
    [enqueueSave],
  );

  const replaceNodes = useCallback(
    (
      updater:
        | VisualCanvasNode[]
        | ((current: VisualCanvasNode[]) => VisualCanvasNode[]),
      immediate = false,
      trackHistory = true,
    ) => {
      const current = nodesRef.current;
      const next = typeof updater === "function" ? updater(current) : updater;
      if (next === current) {
        if (immediate) scheduleSave(true);
        return;
      }
      if (trackHistory) {
        recordHistory({ nodes: current, edges: edgesRef.current });
      }
      // Publish and queue the snapshot before returning to the submit handler.
      // React may defer or replay a state updater, so it cannot own save effects.
      nodesRef.current = next;
      setNodes(next);
      scheduleSave(immediate);
    },
    [recordHistory, scheduleSave],
  );
  const patchNode = useCallback(
    (nodeId: string, patch: Partial<VisualCanvasNode>, immediate = false) => {
      replaceNodes((current) => {
        let changed = false;
        const next = current.map((node) => {
          if (node.id !== nodeId) return node;
          const record = node as unknown as Record<string, unknown>;
          const unchanged = Object.entries(patch).every(
            ([key, value]) =>
              JSON.stringify(record[key]) === JSON.stringify(value),
          );
          if (unchanged) return node;
          changed = true;
          const next = { ...node, ...patch } as VisualCanvasNode;
          if (
            (node.kind === "text" &&
              next.kind === "text" &&
              node.text !== next.text) ||
            (node.kind !== "text" &&
              next.kind !== "text" &&
              node.asset_id !== next.asset_id)
          )
            next.approved = false;
          if (
            node.kind === "image" &&
            next.kind === "image" &&
            node.asset_id !== next.asset_id &&
            !("design_card_id" in patch)
          ) {
            next.design_card_id = null;
            next.design_card_revision = null;
          }
          return next;
        });
        return changed ? next : current;
      }, immediate);
    },
    [replaceNodes],
  );
  const replaceEdges = useCallback(
    (
      updater:
        | VisualCanvasEdge[]
        | ((current: VisualCanvasEdge[]) => VisualCanvasEdge[]),
      immediate = false,
      trackHistory = true,
    ) => {
      const current = edgesRef.current;
      const next = typeof updater === "function" ? updater(current) : updater;
      if (next === current) {
        if (immediate) scheduleSave(true);
        return;
      }
      if (trackHistory) {
        recordHistory({ nodes: nodesRef.current, edges: current });
      }
      edgesRef.current = next;
      setEdges(next);
      scheduleSave(immediate);
    },
    [recordHistory, scheduleSave],
  );

  const replaceNodeInput = useCallback(async (
    nodeId: string, draft: VisualCanvasGenerationDraft, incoming: VisualCanvasEdge[],
  ) => {
    // Restoring an input is an edit that can repair the failed draft. Do not
    // require that invalid draft to save first; queued writes still use CAS.
    if (conflictRef.current) throw new Error("画布存在保存冲突，请先选择要使用的版本");
    if (!nodesRef.current.some(node => node.id === nodeId)) throw new Error("节点已不存在");
    if (incoming.some(edge => edge.target_node_id !== nodeId || !nodesRef.current.some(node => node.id === edge.source_node_id)))
      throw new Error("输入版本引用的上游节点已不存在，请先修复引用。");
    recordHistory({ nodes: nodesRef.current, edges: edgesRef.current });
    const nextNodes = nodesRef.current.map(node => node.id === nodeId && node.kind !== "text"
      ? { ...node, generation_draft: draft } as VisualCanvasNode : node);
    const nextEdges = [...edgesRef.current.filter(edge => edge.target_node_id !== nodeId), ...incoming];
    nodesRef.current = nextNodes;
    edgesRef.current = nextEdges;
    setNodes(nextNodes);
    setEdges(nextEdges);
    scheduleSave(true);
    // Keep the complete pending draft on conflict; never save nodes and edges separately.
    await prepareCanvasForAgent();
  }, [prepareCanvasForAgent, recordHistory, scheduleSave]);

  const replaceProjectCardIds = useCallback(
    async (ids: string[], association?: { nodeId: string; cardId: string }) => {
      projectCardIdsRef.current = ids;
      setProjectCardIds(ids);
      if (association)
        patchNode(
          association.nodeId,
          { design_card_id: association.cardId },
          true,
        );
      else scheduleSave(true);
      await prepareCanvasForAgent();
    },
    [patchNode, prepareCanvasForAgent, scheduleSave],
  );

  const registerReferenceImage = useCallback(
    async (input: Omit<ReferenceImageInput, "expected_revision">) => {
      await prepareCanvasForAgent();
      let result: ReferenceImageResult | undefined;
      const operation = saveQueue.current.then(async () => {
        if (conflictRef.current) throw new Error("画布存在保存冲突，请先处理");
        pendingSaves.current++;
        try {
          const expectedRevision = revisionRef.current;
          result = await registerImage(projectId, {
            ...input,
            expected_revision: revisionRef.current,
          });
          if (result.revision > expectedRevision + Number(!result.reused)) {
            throw new Error(
              "登记已完成，但项目随后发生变化，请重新读取后再关联",
            );
          }
          revisionRef.current = result.revision;
          if (
            !result.reused &&
            !projectCardIdsRef.current.includes(result.card.id)
          ) {
            registeredCards.current.set(
              result.card.id,
              ++registrationVersion.current,
            );
            projectCardIdsRef.current = [
              ...projectCardIdsRef.current,
              result.card.id,
            ];
          }
          metadataWritten.current = true;
          setProjectCardIds(projectCardIdsRef.current);
        } catch (error) {
          if (
            error instanceof ApiError &&
            error.status === 409 &&
            error.problem.code === "canvas_revision_conflict" &&
            error.problem.current
          )
            registerConflict(error.problem.current as VisualCanvasDocument);
          throw error;
        } finally {
          pendingSaves.current--;
        }
      });
      saveQueue.current = operation.catch(() => undefined);
      await operation;
      return result!;
    },
    [prepareCanvasForAgent, projectId, registerConflict],
  );

  const readCanvas = useCallback(
    () =>
      structuredClone({
        revision: revisionRef.current,
        conflict: conflictRef.current,
        nodes: nodesRef.current,
        edges: edgesRef.current,
        groups: groupsRef.current,
        projectCardIds: projectCardIdsRef.current,
      }),
    [],
  );

  const resolveConflict = useCallback(
    async (choice: "server" | "local") => {
      if (!conflictRef.current) return;
      if (autoSave.current) clearTimeout(autoSave.current);
      autoSave.current = undefined;
      // Keep the conflict guard raised until all old saves have settled. Otherwise
      // a queued draft could overwrite the server snapshot chosen by the user.
      if (pendingSaves.current > 0) {
        let queued: Promise<void>;
        do {
          queued = saveQueue.current;
          await queued;
        } while (queued !== saveQueue.current);
      }
      const current = conflictSnapshot.current;
      if (!current) return;
      revisionRef.current = current.revision;
      conflictRef.current = false;
      conflictSnapshot.current = undefined;
      saveFailureRef.current = "";
      setSaveMessage("");
      setSaveErrorCode(undefined);
      setConflict(undefined);
      if (choice === "server") {
        nodesRef.current = current.nodes;
        edgesRef.current = current.edges;
        setNodes(current.nodes);
        setEdges(current.edges);
        applyCanvasMetadata(current);
        clearHistory();
        setSaveState("saved");
      } else {
        enqueueSave(nodesRef.current, edgesRef.current);
        await saveQueue.current;
      }
    },
    [applyCanvasMetadata, clearHistory, enqueueSave],
  );

  return {
    saveNow: () => scheduleSave(true),
    readCanvas,
    resolveConflict,
    groups,
    groupsRef,
    setGroups,
    projectCardIds,
    projectCardIdsRef,
    replaceProjectCardIds,
    registerReferenceImage,
    applyCanvasMetadata,
    revisionRef,
    nodesRef,
    edgesRef,
    conflictRef,
    saveFailureRef,
    autoSave,
    nodes,
    setNodes,
    edges,
    setEdges,
    saveState,
    setSaveState,
    saveMessage,
    saveErrorCode,
    setSaveMessage,
    conflict,
    setConflict,
    enqueueSave,
    recordHistory,
    clearHistory,
    undo,
    redo,
    prepareCanvasForAgent,
    applyServerCanvas,
    replaceNodes,
    patchNode,
    replaceNodeInput,
    replaceEdges,
  };
}
