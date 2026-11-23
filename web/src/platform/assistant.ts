/** Request the page-owned assistant without coupling features to the application shell. */
export function openAmadeus(source?: {
  application: string;
  projectId?: string;
  title?: string;
}): Promise<void> {
  // Common conversation and agent execution belong to the paired Core service.
  // No project draft is uploaded or changed by opening this entry.
  void source;
  window.open("http://127.0.0.1:9310/model-test", "_blank", "noopener,noreferrer");
  return Promise.resolve();
}

export type AmadeusMutation = {
  resource: string;
  projectId?: string;
  elementId?: string;
};

type ProjectRefresh = "updated" | "dirty";

export function refreshAmadeusProject(target: AmadeusMutation) {
  let result: Promise<ProjectRefresh> | undefined;
  window.dispatchEvent(
    new CustomEvent("future-props:amadeus-project-refresh", {
      detail: {
        ...target,
        respond: (refresh: () => Promise<ProjectRefresh>) => {
          result ??= Promise.resolve().then(refresh);
        },
      },
    }),
  );
  return result;
}

export function subscribeAmadeusMutation(
  target: AmadeusMutation,
  refresh: () => Promise<ProjectRefresh>,
) {
  const eventName = "future-props:amadeus-project-refresh";
  const handler = (event: Event) => {
    const change = (
      event as CustomEvent<
        AmadeusMutation & {
          respond: (refresh: () => Promise<ProjectRefresh>) => void;
        }
      >
    ).detail;
    if (
      change.resource === target.resource &&
      change.projectId === target.projectId
    )
      change.respond(refresh);
  };
  window.addEventListener(eventName, handler);
  return () => window.removeEventListener(eventName, handler);
}
