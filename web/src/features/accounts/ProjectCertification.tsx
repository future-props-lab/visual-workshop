import { useLayoutEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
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
  kind: "visual" | "galgame";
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
  const current = useRef<object | null>(null);
  useLayoutEffect(() => {
    current.current = {};
    return () => {
      current.current = null;
    };
  }, [cache, id, revision, is_official]);

  async function submit() {
    const request = current.current;
    const result = await api.PATCH(
      "/v1/account/project-certification/{kind}/{project_id}",
      {
        params: { path: { kind, project_id: id } },
        body: { is_official: !is_official, expected_revision: revision },
      },
    );
    await unwrap(result);
    if (request && current.current === request)
      void cache.invalidateQueries({ queryKey });
  }

  return <Certification project={project} onSubmit={submit} />;
}
