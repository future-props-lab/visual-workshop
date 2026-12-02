import { useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link2 } from "lucide-react";
import { apiErrorMessage } from "@platform/api/errors";
import { SearchablePickerDialog } from "@shared/ui/SearchablePickerDialog";
import { useConfirmation } from "@shared/ui/useConfirmation";
import type { Card } from "./api";
import { listSettings, settingsKey, settingLabels, settingImpact, associateSetting } from "./projectSettingsApi";
import { SettingConfirmation } from "./SettingConfirmation";
export function ProjectSettingCardBinding({ project, card, disabled, readOnly, onUpdated }: {
  project?: string; card: Card; disabled: boolean; readOnly: boolean; onUpdated: (card: Card) => void;
}) {
  const client = useQueryClient();
  const query = useQuery({ queryKey: settingsKey(project ?? ""), queryFn: ({ signal }) => listSettings(project!, signal), enabled: !!project });
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState(false);
  const flight = useRef(false);
  const [notice, setNotice] = useState("");
  const host = useRef<HTMLElement>(null);
  const confirmation = useConfirmation({ portalContainer: host.current?.closest("dialog") });
  if (card.kind === "storyboard") return null;
  const label = settingLabels[card.kind];
  const choices = (query.data ?? []).filter(item => item.kind === card.kind);
  async function refresh() {
    await Promise.all(["visual-project-settings", "visual-asset-cards", "visual-project-cards", "visual-script", "visual-workshop-canvas"]
      .map(key => client.invalidateQueries({ queryKey: [key] })));
  }
  return <section className="card-script-binding" ref={host} aria-label={`关联项目${label}`}>
    <h4><Link2 size={16} aria-hidden />项目{label}</h4>
    {!project ? <p>在项目中打开此卡以关联{label}。</p> : <>
      {query.isPending && <p role="status">正在读取项目{label}…</p>}
      {query.isSuccess && !choices.some(item => item.card_id === card.id) && <p className="card-association-empty">未关联</p>}
      {choices.filter(item => item.card_id === card.id).map(item => <div className="project-setting-bound" key={item.id}><span>{item.title}</span>
        {!readOnly && <button disabled={disabled || busy} onClick={async () => {
          if (flight.current) return; flight.current = true; setNotice("");
          try {
            if (!await confirmation.confirm({ title: "解除项目设定关联？", description: "保留双方名称、描述，停止同步。", confirmLabel: "解除关联" })) return;
            setBusy(true); await associateSetting(item, { action: "unlink" }); await refresh();
          } catch (error) { setNotice(apiErrorMessage(error)); } finally { flight.current = false; setBusy(false); }
        }}>解除关联</button>}
      </div>)}
      {!readOnly && <button type="button" disabled={disabled || busy || card.archived || !query.isSuccess} onClick={() => setPicking(true)}>关联{label}</button>}
      {disabled && !readOnly && <small>请先保存当前卡片修改，再调整项目设定关联。</small>}
      {query.isError && <p role="alert">{apiErrorMessage(query.error)}<button onClick={() => void query.refetch()}>重试</button></p>}
    </>}
    {notice && <p role="alert">{notice}</p>}
    {picking && <SearchablePickerDialog title={`选择项目${label}`} searchLabel={`搜索项目${label}`}
      items={choices.filter(item => item.card_id !== card.id).map(item => ({ id: item.id, label: item.title, detail: item.design ?? "" }))}
      onClose={() => setPicking(false)} onChoose={async chosen => {
        const setting = choices.find(item => item.id === chosen?.id); if (!setting || flight.current) return;
        flight.current = true; setBusy(true); setNotice("");
        try {
        setPicking(false);
        const impact = await settingImpact(setting, card.id);
        if (!await confirmation.confirm({ title: "用项目设定覆盖当前卡片？", confirmLabel: "覆盖并关联", description:
          <SettingConfirmation impact={impact} source={setting} target={card} /> })) return;
        const result = await associateSetting(setting, { action: "link", direction: "setting_to_card", card_id: card.id, confirmation: impact.confirmation });
        if (result.card) onUpdated(result.card); await refresh();
        } catch (error) { setNotice(apiErrorMessage(error)); }
        finally { flight.current = false; setBusy(false); }
      }} />}
    {confirmation.dialog}
  </section>;
}
