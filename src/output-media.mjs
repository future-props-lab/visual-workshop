/** Public output-media SDK. The caller owns authentication and transport. */
export function outputMediaClient(request, readContent) {
  const base = '/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}';
  return {
    content: (path, signal, range) => {
      if (!readContent) throw new Error('This client has no streaming transport');
      return readContent(path, signal, range);
    },
    describe: (path, signal) => request('GET', base + '/media', {path}, signal),
    preview: (path, signal) => request('GET', base + '/preview', {path}, signal, true),
  };
}
