"""Export pure source text splitting examples; no service or business data."""
import json
from pathlib import Path
from fpl_visual.workshop.script_blocks import split_script_text

shot = "7d660ee8-6a12-40ae-9b44-e25c4e82a73d"
texts = ["", "普通叙述", "旁白：叙述\n", "Alice：Hello\r\n\r\n音乐：主题曲\n", "角色（内心）：心声\n声音：风声\n", "角色(OS):thought\n", "　角色：Unicode indentation\n", "画面：看\r动作:移动\r\n结尾：停", "中文🧭\v下一行\u0085第三行\u2028末尾", "\n\n正文\n  \t\n尾部", "角色123456789012345678901234：太长的说话者", "\n".join(str(i) for i in range(205))]
cases = [{"shot_id": shot, "text": text, "blocks": split_script_text(text, shot)} for text in texts]
destination = Path(__file__).resolve().parents[1] / "internal/project/testdata/python-script-blocks.json"
destination.parent.mkdir(parents=True, exist_ok=True)
destination.write_text(json.dumps(cases, ensure_ascii=False, indent=2) + "\n")
print(json.dumps({"cases": len(cases)}))
