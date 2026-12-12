import { guardedNavigation } from "@fpl/navigation";

/** Recovery never retries API writes and uses the same navigation guard as desktop updates. */
export function recoverPage(home = false) {
  const proceed = () => {
    if (home) window.location.assign("/v1/app/core?target=home");
    else window.location.reload();
  };
  guardedNavigation(proceed, true);
}
