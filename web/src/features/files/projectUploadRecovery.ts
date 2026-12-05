/** Upload identity belongs to an explicit attempt, never a content signature.
 * File object identity keeps retries of the same UI job together. An existing
 * caller operation ID takes priority. Account/service/project scope isolates
 * retained attempts, and all uncertain retries are read-only receipt lookups.
 */
export type ProjectUploadReceipt<T> = {
  request_id: string;
  state: "pending" | "completed";
  file?: T;
};
type Attempt<T> = { id: string; started: boolean; active?: Promise<T> };
export class ProjectUploadRecovery<T> {
  private files = new WeakMap<object, Map<string, Attempt<T>>>();
  constructor(private newId: () => string = () => crypto.randomUUID()) {}
  async run(options: {
    file: object;
    scope: string;
    requestId?: string;
    post: (id: string) => Promise<T>;
    receipt: (id: string) => Promise<ProjectUploadReceipt<T>>;
    verifyScope: () => Promise<void>;
  }): Promise<T> {
    let attempts = this.files.get(options.file);
    if (!attempts) {
      attempts = new Map();
      this.files.set(options.file, attempts);
    }
    const key = JSON.stringify([options.scope, options.requestId ?? null]);
    let attempt = attempts.get(key);
    if (!attempt) {
      attempt = { id: options.requestId || this.newId(), started: false };
      attempts.set(key, attempt);
    }
    if (attempt.active) return attempt.active;
    const current = attempt;
    current.active = (async () => {
      let file: T;
      if (!current.started) {
        // Set before network I/O: even a lost request/response cannot authorize
        // a second POST. A receipt 404 does not prove the first request unissued.
        current.started = true;
        file = await options.post(current.id);
      } else {
        const result = await options.receipt(current.id);
        if (result.request_id !== current.id || result.state !== "completed" || !result.file)
          throw new Error(`上传结果尚未确认，请保留操作号 ${current.id} 并继续核对；不会重新上传。`);
        file = result.file;
      }
      await options.verifyScope();
      return file;
    })();
    try {
      return await current.active;
    } finally {
      current.active = undefined;
    }
  }
}
