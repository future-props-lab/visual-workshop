import { useQuery } from "@tanstack/react-query";
import { useAccountId } from "@platform/auth/AccountAccess";

/** Project-level shortcut; old service mode hides it when the embedded API is absent. */
export function ProjectFilesLink() {
  const account = useAccountId();
  const match = location.pathname.match(
    /^\/apps\/[^/]+\/(?:projects|knowledge-bases)\/([^/]+)/,
  );
  const available = useQuery({
    queryKey: ["project-file-workspace", account],
    enabled: !!match,
    staleTime: 300000,
    retry: false,
    queryFn: async () =>
      (await fetch("/v1/app/file-projects", { credentials: "include" })).ok,
  });
  return match && available.data ? (
    <a
      className="workshop-secondary"
      href={
        "/core/project-files?project=" +
        encodeURIComponent(decodeURIComponent(match[1]))
      }
    >
      项目文件
    </a>
  ) : null;
}
