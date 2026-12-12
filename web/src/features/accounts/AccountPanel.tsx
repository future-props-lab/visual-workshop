import { AccountPanel as SharedAccountPanel } from "@fpl/account-ui";
import { useTransferProgress } from "@platform/api/useTransferProgress";
import { LoadingState } from "@shared/ui/LoadingState";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import * as account from "./api";
import { accountAllows } from "./permissions";

type Props = { session: account.AccountSessionContext; hiddenEntries?: boolean };

export function AccountPanel(props: Props) {
  const { run, progress } = useTransferProgress();
  return (
    <SharedAccountPanel
      {...props}
      commands={account}
      canWrite={accountAllows(props.session.me, "content.write")}
      ResponsiveImage={ResponsiveImage}
      LoadingState={LoadingState}
      putAvatar={(file, revision) =>
        run((onProgress) => account.putAvatar(file, revision, { onProgress }))
      }
      transferFeedback={<TransferFeedback progress={progress} />}
    />
  );
}
