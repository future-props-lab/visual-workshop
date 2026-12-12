import { useLayoutEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ApiError } from "@fpl/http-errors";
import {
  ProjectCertification as Certification,
  type CertificationProject,
} from "@fpl/account-ui/project-certification";
import { api, unwrap } from "@platform/api/client";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";

type Props = {
  kind: "visual";
  project: CertificationProject;
  queryKey: readonly unknown[];
};

export function ProjectCertification(props: Props) {
  const owner = useAccountId();
  const allowed = useAccountPermission("projects.certify");
  const writable = useAccountPermission("content.write");
  if (!owner || !allowed || !writable) return null;
  return (
    <AuthorizedCertification
      key={JSON.stringify([owner, props.kind])}
      {...props}
    />
  );
}

function AuthorizedCertification({ kind, project, queryKey }: Props) {
  const cache = useQueryClient();
  const { id, revision, is_official } = project;
  // A new grant or project must not inherit a previous request's cache effects.
  const current = useRef<{ operationId: string } | null>(null);
  useLayoutEffect(() => {
    current.current = { operationId: crypto.randomUUID() };
    return () => {
      current.current = null;
    };
  }, [cache, id, revision, is_official]);

  async function submit() {
    const request = current.current;
    if (!request) return;
    try {
      const result = await api.PATCH(
        "/v1/account/project-certification/{kind}/{project_id}",
        {
          params: { path: { kind, project_id: id } },
          headers: { "X-FPL-Operation-ID": request.operationId },
          body: { is_official: !is_official, expected_revision: revision },
        },
      );
      await unwrap(result);
      if (current.current === request) void cache.invalidateQueries({ queryKey });
    } catch (cause) {
      // An unreadable reply or failed transport may follow a durable commit.
      // Refresh the original list; never automatically resubmit the write.
      const uncertain = !(cause instanceof ApiError) || cause.status >= 500;
      if (uncertain && current.current === request) void cache.invalidateQueries({ queryKey });
      if (uncertain) throw new Error("提交结果未确认，已请求刷新项目，请先核对当前标记；重试将使用原操作标识。");
      throw cause;
    }
  }

  return <Certification project={project} onSubmit={submit} />;
}
