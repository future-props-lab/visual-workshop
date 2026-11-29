import * as Tabs from "@radix-ui/react-tabs";
import type { ReactNode } from "react";

export type ScriptResourceTab = "script" | "settings";

/** Keep both directories mounted so switching never resets search or expansion. */
export function ScriptResourceTabs({ value, onChange, directory, settings }: {
  value: ScriptResourceTab;
  onChange: (value: ScriptResourceTab) => void;
  directory: ReactNode;
  settings: ReactNode;
}) {
  return <Tabs.Root className="script-resource-tabs" value={value} onValueChange={value => onChange(value as ScriptResourceTab)}>
    <Tabs.List aria-label="项目资源分区" className="script-resource-tab-list">
      <Tabs.Trigger value="script">剧本目录</Tabs.Trigger>
      <Tabs.Trigger value="settings">项目设定</Tabs.Trigger>
    </Tabs.List>
    <Tabs.Content value="script" forceMount className="script-resource-panel script-resource-directory" aria-label="剧本目录">{directory}</Tabs.Content>
    <Tabs.Content value="settings" forceMount className="script-resource-panel" aria-label="项目设定目录">{settings}</Tabs.Content>
  </Tabs.Root>;
}
