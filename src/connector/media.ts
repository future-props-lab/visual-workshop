/** Authenticated owner-only media reads over DSH's transport-independent Connection. */
import { randomBytes } from "node:crypto";
export function installMedia(ctx: any, client: any, bindings: any) {
  const grants = new Map<
    string,
    { path: any; session: string; expires: number }
  >();
  const registration = ctx.inject(["connection"], (scope: any) => {
    scope.effect(() =>
      scope.connection.fetch.register({
        path: "/api/fpl-visual-media",
        methods: ["GET"],
        requestBody: "buffered",
        async fetch(request: Request) {
          try {
            const url = new URL(request.url),
              session = url.searchParams.get("session") || "";
            const { identity } = await client.credentials();
            const binding = await bindings.get(session, identity);
            if (!binding) return new Response("项目未绑定", { status: 403 });
            const path = {
              project_id: url.searchParams.get("project") || "",
              node_id: url.searchParams.get("node") || "",
              output_id: url.searchParams.get("output") || "",
            };
            if (
              path.project_id !== binding.project_id ||
              !path.node_id ||
              !path.output_id
            )
              return new Response("输出范围不符", { status: 403 });
            if (url.searchParams.get("action") === "preview") {
              const data = await client.media.preview(path, request.signal);
              return new Response(data, {
                headers: {
                  "Content-Type": "image/jpeg",
                  "Cache-Control": "private, no-store",
                },
              });
            }
            if (url.searchParams.get("action") === "ticket") {
              await client.request(
                "GET",
                "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/media",
                { path },
                request.signal,
              );
              for (const [key, value] of grants)
                if (value.expires < Date.now()) grants.delete(key);
              if (grants.size >= 256)
                grants.delete(grants.keys().next().value!);
              const ticket = randomBytes(24).toString("hex");
              grants.set(ticket, {
                path,
                session,
                expires: Date.now() + 10 * 60_000,
              });
              url.searchParams.delete("action");
              url.searchParams.set("ticket", ticket);
              return Response.json(
                { url: url.pathname + url.search },
                { headers: { "Cache-Control": "no-store" } },
              );
            }
            const grant = grants.get(url.searchParams.get("ticket") || "");
            if (
              !grant ||
              grant.expires < Date.now() ||
              grant.session !== session ||
              JSON.stringify(grant.path) !== JSON.stringify(path)
            )
              return new Response("播放地址已过期，请重新载入", {
                status: 403,
              });
            const upstream = await client.content(
              path,
              request.signal,
              request.headers.get("range") || undefined,
            );
            const headers = new Headers({
              "Cache-Control": "private, no-store",
              "X-Content-Type-Options": "nosniff",
            });
            for (const key of [
              "content-type",
              "content-length",
              "content-range",
              "accept-ranges",
            ])
              if (upstream.headers.has(key))
                headers.set(key, upstream.headers.get(key)!);
            if (
              upstream.ok &&
              !/^video\//.test(headers.get("content-type") || "")
            ) {
              await upstream.body?.cancel();
              return new Response("不支持的视频格式", { status: 415 });
            }
            return new Response(upstream.body, {
              status: upstream.status,
              headers,
            });
          } catch {
            return new Response("工坊媒体暂不可用", { status: 503 });
          }
        },
      }),
    );
  });
  ctx.effect(() => () => {
    grants.clear();
    registration.dispose();
  });
}
