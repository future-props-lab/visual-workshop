import { useQueryClient } from "@tanstack/react-query";
import { createProjectCertification } from "@fpl/account-ui/certification-action";
import { api, unwrap } from "@platform/api/client";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";

export const ProjectCertification = createProjectCertification<"visual">({
  useAccountId,
  useAccountPermission,
  useRequest({ kind, project, queryKey }) {
    const cache = useQueryClient();
    const { id, revision, is_official } = project;
    return {
      cache,
      refresh() {
        void cache.invalidateQueries({ queryKey });
      },
      async submit(operationId) {
        const result = await api.PATCH(
          "/v1/account/project-certification/{kind}/{project_id}",
          {
            params: { path: { kind, project_id: id } },
            headers: { "X-FPL-Operation-ID": operationId },
            body: { is_official: !is_official, expected_revision: revision },
          },
        );
        await unwrap(result);
      },
    };
  },
});
