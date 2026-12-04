/** Resolve only public, owner-authenticated output previews; never accept media URLs. */
export async function referencePreview(
  client: any,
  target: any,
  signal: AbortSignal,
) {
  const valid = (value: any) =>
    typeof value === "string" && /^[\w-]{1,128}$/.test(value);
  if (
    target?.project_resource !== "visual" ||
    target.element_kind !== "node" ||
    !valid(target.project_id) ||
    !valid(target.element_id)
  )
    return null;
  const path = { project_id: target.project_id, node_id: target.element_id };
  try {
    return await client.request(
      "GET",
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/preview",
      { path },
      signal,
      true,
    );
  } catch (error: any) {
    if (!["FPL_HTTP_404", "operation_not_found"].includes(error.code))
      throw error;
  } // Older providers: output-only compatibility.
  const canvas = await client.request(
    "GET",
    "/v1/visual-workshop/projects/{project_id}/canvas",
    { path: { project_id: path.project_id } },
    signal,
  );
  const node = canvas.nodes?.find((node: any) => node.id === path.node_id);
  if (!node || !["image", "video"].includes(node.kind)) return null;
  let output = node.final_output_id;
  if (!output) {
    const result = await client.request(
      "GET",
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs",
      { path, query: { page: 1, page_size: 100 } },
      signal,
    );
    output = result.items
      ?.filter(
        (item: any) => item.node_id === path.node_id && item.kind === node.kind,
      )
      .sort(
        (a: any, b: any) =>
          Number(b.is_final) - Number(a.is_final) || b.version - a.version,
      )[0]?.id;
  }
  if (!valid(output)) return null;
  return client.media.preview({ ...path, output_id: output }, signal);
}
