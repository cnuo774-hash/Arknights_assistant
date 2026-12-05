#!/usr/bin/env python3
"""Convert CN character_table.json and skill_table.json into reference entries."""

import argparse
import json
from pathlib import Path
from urllib.parse import quote

PROFESSIONS = {
    "CASTER": "术师", "MEDIC": "医疗", "PIONEER": "先锋",
    "SNIPER": "狙击", "SPECIAL": "特种", "SUPPORT": "辅助",
    "TANK": "重装", "WARRIOR": "近卫",
}
BRANCHES = {
    "splashcaster": "扩散术师", "corecaster": "中坚术师", "craftsman": "工匠",
    "fighter": "斗士", "bearer": "执旗手", "lord": "领主", "centurion": "强攻手",
    "guardian": "守护者", "ringhealer": "群愈师", "artsfghter": "术战者",
    "librator": "解放者", "fastshot": "速射手", "executor": "处决者", "wandermedic": "行医",
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("characters", type=Path)
    parser.add_argument("skills", type=Path)
    args = parser.parse_args()
    characters = json.loads(args.characters.read_text(encoding="utf-8"))
    skills = json.loads(args.skills.read_text(encoding="utf-8"))
    records = []
    for code, entry in sorted(characters.items(), key=lambda item: (item[1]["name"], item[0])):
        if not code.startswith("char_") or entry.get("isNotObtainable"):
            continue
        name = entry["name"]
        profession = PROFESSIONS[entry["profession"]]
        rarity = int(entry["rarity"].removeprefix("TIER_"))
        english = entry.get("appellation") or name
        branch = BRANCHES.get(entry["subProfessionId"])
        page = "Amiya" if name == "阿米娅" else name
        lines = [
            f"# {name}",
            f"来源 https://prts.wiki/w/{quote(page)}",
            f"关键词 {english} {profession} {rarity}星",
            f"{name}（{english}）是{rarity}星{profession}干员"
            + (f"，分支为{branch}。" if branch else "。"),
        ]
        skill_names = [
            skills[skill["skillId"]]["levels"][0]["name"]
            for skill in entry.get("skills", []) if skill["skillId"]
        ]
        if skill_names:
            labeled = [f"{i}技能「{label}」" for i, label in enumerate(skill_names, 1)]
            lines.append("技能顺序为" + "、".join(labeled) + "。")
        if name == "12F":
            lines.append("12F 无主动技能，天赋「闪避率提升」提供物理闪避。")
        records.append("\n".join(lines))
    dest = Path(__file__).resolve().parents[1] / "data" / "arknights_real_kb.txt"
    dest.write_text("\n\n".join(records) + "\n", encoding="utf-8")
    print(f"{len(records)} 干员条目")


if __name__ == "__main__":
    main()
