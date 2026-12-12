import { ApplicationUpdateNotice } from "@fpl/core-ui/lifecycle";
import { APPLICATION_ID } from "@platform/api/studioAuth";
import { recoverPage } from "@fpl/navigation";
export function ApplicationUpdate() {
  return (
    <ApplicationUpdateNotice
      application={APPLICATION_ID}
      onRefresh={() => recoverPage()}
    />
  );
}
