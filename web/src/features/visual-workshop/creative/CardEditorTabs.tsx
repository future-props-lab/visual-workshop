import * as Tabs from "@radix-ui/react-tabs";

export function CardEditorTabs({
  readOnly,
  canGenerate,
}: {
  readOnly: boolean;
  canGenerate: boolean;
}) {
  return (
    <Tabs.List className="card-editor-tabs" aria-label="设定卡编辑分区">
      <Tabs.Trigger value="design">
        设定
      </Tabs.Trigger>
      <Tabs.Trigger value="materials">
        关联
      </Tabs.Trigger>
      {!readOnly && canGenerate && (
        <Tabs.Trigger value="generation">
          生成
        </Tabs.Trigger>
      )}
    </Tabs.List>
  );
}
