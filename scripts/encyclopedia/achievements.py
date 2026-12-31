"""从原版成就表和双语文本生成离线图鉴。入口为 generate(game, output, keys)。"""

import json
import re
import runpy
from collections import Counter
from pathlib import Path

import UnityPy
from UnityPy.helpers.TypeTreeGenerator import TypeTreeGenerator


HERE = Path(__file__).resolve().parent
# 成就判定和提示已经按此版本的 Assembly-CSharp.dll 核对。更新程序集后需重新复核。
ASSEMBLY_SHA256 = "35475698c4f8212fb67e2345f1c4427c3e6953be0ab3d049cd5af61fca6df67c"
GROUPS = {"gathering", "construction", "icarus", "exploration", "production", "power", "challenge", "combat"}


def _prototypes(game):
    """沿用工厂提取器解析资源引用，按 Unity 类型树读取成就原型，不启动游戏。"""
    extractor = runpy.run_path(str(HERE.parent / "factory/extract-infrastructure-facts.py"))["load_extractor"]()
    data = game / "DSPGAME_Data"
    lock = json.loads((HERE / "source-lock.json").read_text("utf-8"))
    if extractor.sha256_of(data / "Managed/Assembly-CSharp.dll") != ASSEMBLY_SHA256:
        raise ValueError("成就判定程序集已变更，请复核成就提示和黑雾模式限制")
    if extractor.sha256_of(data / "resources.assets") != lock["resourcesSha256"]:
        raise ValueError("成就资源与图鉴锁定的游戏版本不一致")

    assets = extractor.Assets(UnityPy, str(data))
    assets.env.typetree_generator = TypeTreeGenerator(assets.files["resources.assets"].unity_version)
    assets.env.typetree_generator.load_local_game(str(game))
    (ptr,) = assets.container["prototypes/achievementprotoset"]
    return assets.resolve(ptr).read_typetree()["dataArray"]


def _locale(game, number, required):
    """成就文本位于 base.txt。只读原版中英文，不合并用户翻译或猜测缺失的键。"""
    raw = (game / "Locale" / number / "base.txt").read_bytes()
    encoding = "utf-16" if raw.startswith((b"\xff\xfe", b"\xfe\xff")) else "utf-8-sig"
    strings = {}
    for line in raw.decode(encoding).splitlines():
        fields = line.split("\t", 3)
        key = fields[0]
        if key not in required:
            continue
        if key in strings or len(fields) != 4 or not fields[3].strip() or fields[3] == key:
            raise ValueError(f"成就本地化重复或无效：{number}/{key}")
        strings[key] = fields[3]
    if missing := required - strings.keys():
        raise ValueError(f"成就本地化缺失：{number}/{sorted(missing)}")
    return strings


def _check_target(row, text, language):
    """对照原型进度目标，兼容中英文千分位、数量级和能量单位。"""
    target = row["TargetValue"]
    # 单次解锁项的目标为 1，具体阈值在判定参数中。种太阳的四处位置由文本逐一列举。
    if target == 1 or row["DeterminatorName"] == "ACH_BroadcastStar":
        return
    # 英文物品名（如 Titanium）首字母不表示数量级，只有独立前缀或 GJ 等单位才换算。
    for amount, prefix in re.findall(r"(\d+)\s*([KMGTPE](?![a-z]))?", text.replace(",", "")):
        scale = 1000 ** " KMGTPE".index(prefix or " ")
        if int(amount) * scale == target:
            return
    raise ValueError(f"成就 {row['ID']} 的{language}描述与原型进度目标 {target} 不符")


def _related(link, keys, technologies):
    """物品和建筑由主提取器分配实体键。科技与物品编号可重复，分别查表。"""
    related = []
    for item_id in link.get("items", []):
        key = keys.get(item_id)
        if not isinstance(key, str) or not re.fullmatch(r"(?:building|item):[^:\s]+", key):
            raise ValueError(f"成就 {link['id']} 找不到物品或建筑：{item_id}")
        related.append(key)
    for tech_id in link.get("techs", []):
        related.append("technology:" + technologies[str(tech_id)]["id"])
    related.extend("resource:" + name for name in link.get("resources", []))
    if len(set(related)) != len(related):
        raise ValueError(f"成就 {link['id']} 有重复关联")
    return related


def generate(game: Path, output: Path, keys: dict[int, str]) -> int:
    """按游戏 ID 输出成就。收录范围、编号、名称、条件和元数据许可均以游戏为准。"""
    rows = _prototypes(game)
    links = json.loads((HERE / "achievement-links.json").read_text("utf-8"))
    technologies = json.loads((HERE / "technology-ids.json").read_text("utf-8"))
    by_id = {link["id"]: link for link in links}
    for source, records, field in (("原型表", rows, "ID"), ("关联表", links, "id")):
        counts = Counter(record[field] for record in records)
        if not counts:
            raise ValueError(f"成就{source}为空")
        if duplicates := [i for i, count in counts.items() if count > 1]:
            raise ValueError(f"成就{source}编号重复：{duplicates}")
    if mismatch := {row["ID"] for row in rows} ^ by_id.keys():
        raise ValueError(f"成就原型与关联表编号不一致：{sorted(mismatch)}")

    required = {row[field] for row in rows for field in ("Name", "Description")}
    if len(required) != 2 * len(rows):
        raise ValueError("成就原型的名称或描述键存在重复，请核对语言表")
    zh = _locale(game, "2052", required)
    en = _locale(game, "1033", required)
    if zh == en:
        raise ValueError("成就中英文语言表完全相同，请核对游戏文本")
    result = []
    for row in sorted(rows, key=lambda r: r["ID"]):
        number = row["ID"]
        link = by_id[number]
        # AchievementLogic 按原型 ID 创建判定器，Steam 使用 PlatformSID。禁止把占位项当成成就。
        if (row["PlatformSID"] != f"ACHIEVEMENT_{number}" or not row["DeterminatorName"]
                or row["DeterminatorName"] != link["rule"] or row["TargetValue"] <= 0):
            raise ValueError(f"成就 {number} 的平台编号或判定条件已变更")
        if link["group"] not in GROUPS or row["AllowUseProperty"] not in (0, 1):
            raise ValueError(f"成就 {number} 的分组或元数据标记无效")
        _check_target(row, zh[row["Description"]], "中文")
        _check_target(row, en[row["Description"]], "英文")

        entry = {"id": number, "name": zh[row["Name"]], "group": link["group"],
                 "condition": zh[row["Description"]]}
        # 原型没有黑雾模式位。分组和前提分别维护，按 ACH_* 判定器及原版获取途径复核。
        # 107 看弹箱消耗，117～119 看护盾、超新星，均不检查黑雾。127 达到四倍速度需要
        # MechaForge 的能量碎片加成，128 的隐藏科技也依赖黑雾掉落。
        if link.get("combat"):
            entry["combat"] = True
        if not row["AllowUseProperty"]:
            entry["noMetadata"] = True
        if tip := link.get("tip"):
            entry["tip"] = tip
        if related := _related(link, keys, technologies):
            entry["related"] = related
        result.append(entry)

    # 全部校验通过后再写盘。每条一行，便于复核游戏更新前后的实际差异。
    content = ",\n".join("  " + json.dumps(entry, ensure_ascii=False) for entry in result)
    output.mkdir(parents=True, exist_ok=True)
    (output / "achievements.json").write_text("[\n" + content + "\n]\n", encoding="utf-8", newline="\n")
    return len(result)
