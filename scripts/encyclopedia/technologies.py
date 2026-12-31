"""从原版科技表和本地化文本生成图鉴。只构造正向关系，反向索引由总生成器维护。"""

import json
import re
from pathlib import Path


# Free Mode Config.techs 只含 1。UITechNode 不允许选中或启动这个初始节点。
_ROOT = 1
_POINTS_PER_ITEM = 3600
# VFInput 的默认按键。离线图鉴不读取玩家的自定义键位。
_KEYS = {1: "W", 2: "S", 9: "空格", 10: "空格", 22: "Shift", 24: "Caps Lock", 92: "Z", 93: "B"}

# UITechNode.metaReqType / metaReqQuantity 对照 PropertySystem.itemNames。
# 判断的是各星区元数据累计产出，和研究扣料、直接解锁消耗分别计算。
_BLUEPRINT_REQUIREMENTS = {
    2701: ("电磁协议", 6),
    2702: ("电磁协议", 30),
    2703: ("能量协议", 30),
    2704: ("结构协议", 30),
    2705: ("信息协议", 30),
    2706: ("引力协议", 30),
}

# 科技原型只存功能编号与数值。按 TechProto.UnlockFunctionText 和简中
# Locale 的单位与含义展示本级变化。带上限、倍率和换算的功能在下方单独处理。
_EFFECTS = {
    1: "建设机控制数量 +{:g}",
    2: "机甲燃烧室功率 +{}W",
    3: "机甲行走速度 +{:g} m/s",
    5: "物品清单容量 +{:g} 行",
    6: "核心能量上限 +{}J",
    7: "手动合成速度 +{:.0%}",
    8: "允许射线接收站消耗引力透镜来提高最大输出功率",
    9: "建设机建设任务 +{:g}",
    10: "建设机飞行速度 +{:g} m/s",
    11: "机甲太空航行速度 +{:g} m/s",
    12: "太阳帆寿命 +{:g} s",
    13: "太阳能射线能量散失 {:.0%}（按当前散失量计算）",
    15: "物流运输机速度 +{:.0%}",
    16: "星际物流运输船速度 +{:.0%}",
    17: "解锁星际物流运输船曲速飞行",
    18: "物流运输机运载量 +{:g}",
    19: "星际物流运输船运载量 +{:g}",
    20: "每次采矿作业消耗的矿物 {:.0%}（按当前消耗量计算）",
    21: "采矿作业速度 +{:.0%}",
    22: "每研究站研究速度 +{:g} Hash/秒",
    24: "储物仓和储液罐垂直建造层数 +{:g}",
    25: "矩阵研究站垂直建造层数 +{:g}",
    26: "戴森球节点修建纬度 +{:g}°",
    27: "机甲曲速飞行速度 +{:g} AU/s",
    28: "蓝图设施数量上限 {:g}",
    29: "运输站输出货物集装数量 +{:g}",
    30: "行星物流运输站仓储上限 +{:g}",
    31: "星际物流运输站仓储上限 +{:g}",
    32: "物流清单容量 +{:g} 列",
    33: "物流清单物品堆叠倍率 +{:g}",
    34: "配送运输机速度 +{:.0%}",
    35: "配送运输机运载量 +{:g}",
    36: "配送范围 +{:g}°",
    37: "{}可建造在水上",
    38: "物品清单容量 +{:g} 列",
    39: "集装分拣器卸货时最多能输出 {:g} 层堆叠货物",
    40: "集装分拣器可同时装卸货，最大化运载速度",
    41: "集装分拣器每次装货最多集装 {:g} 个货物",
    42: "解除传送带线路的坡度限制",
    43: "太阳帆吸附速度 {:g} / 分钟",
    44: "蓝图地基数量上限 {:g}",
    45: "允许移植星球上的植被",
    61: "动能武器伤害 +{:.0%}",
    62: "能量武器伤害 +{:.0%}",
    63: "爆破武器伤害 +{:.0%}",
    64: "电磁武器效果 +{:.0%}",
    65: "机甲能量盾基础半径 +{:g} 米",
    66: "机甲能量盾最大能量 +{}J",
    67: "地面战斗无人机伤害 +{:.0%}",
    68: "地面战斗无人机射速 +{:.0%}",
    69: "地面战斗无人机耐久度 +{:.0%}",
    71: "太空战舰伤害 +{:.0%}",
    72: "太空战舰射速 +{:.0%}",
    73: "太空战斗机耐久度 +{:.0%}",
    74: "行星护盾力场能量效率 +{:.0%}",
    75: "解锁机甲能量盾",
    76: "自动重建标记速度 {:g} 个/秒",
    77: "地面编队数量 +{:g}",
    78: "地面编队槽位 +{:g}",
    79: "太空编队数量 +{:g}",
    80: "太空编队槽位 +{:g}",
    81: "机甲耐久度 +{:g}",
    82: "机甲激光武器攻击距离 +{:g} m",
    83: "机甲激光武器伤害 +{:.1f} hp",
    84: "全单位耐久度 +{:.0%}",
    85: "残骸产出倍率 +{:.0%}（仅战斗模式）",
    86: "解锁能量盾爆破技能",
    99: "通关游戏，研究队列最大长度增加至 32",
}


def _plain_text(text: str, item_tags: dict[str, str]) -> str:
    """还原游戏中的带名称图标，去掉只有图标的标记，保留正文里的物品名。"""
    text = re.sub(r"</?color(?:=[^>]*)?>", "", text)
    # 图标名可能以 n 开头（如能量枢纽 nlsn），先还原图标，再处理换行。
    text = re.sub(r"\\\\(\w+)(-?);", lambda m: item_tags[m[1]] if m[2] else "", text)
    text = text.replace(r"\r\n", "\n").replace(r"\n", "\n")
    text = re.sub(r"\$LKEY_(\d+);", lambda m: _KEYS[int(m[1])], text)
    text = re.sub(r"[^\S\n]+", " ", text).strip().replace(" !", "!")
    if not text or re.search(r"[<>\\{}]|\$[A-Z]", text):
        raise ValueError(f"科技本地化文本为空或含未处理标记：{text!r}")
    return text


def _function_text(code: int, value: float, items: dict[int, str]) -> str:
    """将原型值换成科技树显示值。未识别的功能应中止生成，避免静默遗漏效果。"""
    if code == 4:
        return {1: "解锁机甲低空飞行", 2: "解锁机甲星际航行", 3: "解锁机甲曲速飞行"}[value]
    if code == 23:
        return {
            1: "能够查看星球矿物分布",
            2: "能够查看全行星系矿物储量",
            3: "能够查看 6 光年内行星系的矿物储量",
            4: "能够查看所有行星系矿物储量及珍奇详细情况",
        }[value]
    if code in (2, 6, 66):
        for scale, unit in ((10**9, "G"), (10**6, "M"), (1000, "k"), (1, "")):
            if value >= scale:
                return _EFFECTS[code].format(f"{value / scale:g} {unit}")
    if code in (13, 20):
        value -= 1
    elif code == 22:
        value *= 60
    elif code in (28, 44) and value > 1_000_000:
        return "蓝图无设施数量上限" if code == 28 else "蓝图无地基数量上限"
    elif code == 37:
        return _EFFECTS[code].format(items[int(value)])
    elif code == 43:
        # 原型记录两次吸附之间的游戏帧数，每分钟 3600 帧。
        value = 3600 / value
    elif code == 76 and value >= 1000:
        return "瞬间标记范围内的重建目标"
    elif code in (81, 83):
        value = int(value) // 100
    return _EFFECTS[code].format(value)


def _effect(tech: dict, zh: dict, item_tags: dict, items: dict) -> str:
    """有数值变化时采用实际解锁功能，纯配方科技使用游戏的研究完成文案。"""
    functions = zip(tech["UnlockFunctions"], tech["UnlockValues"], strict=True)
    effects = [_function_text(code, value, items) for code, value in functions]
    if not effects:
        return _plain_text(zh[tech["Conclusion"]], item_tags)
    # 原版初值 1，每级乘 0.94。GameHistoryData 在低于 3.4e-11 时将消耗率置零。
    if tech["ID"] == 3606:
        effects.append("原版初始矿耗下，研究到 390 级后矿耗归零，后续等级不再降低矿耗")
    return "。".join(effects) + "。"


def _names(tech: dict, zh: dict, en: dict, item_tags: dict) -> dict:
    """保留不同原型的真实等级区间，详情可将区间替换为当前选中的等级。"""
    name = {lang: _plain_text(table[tech["Name"]], item_tags) for lang, table in (("zh", zh), ("en", en))}
    low, high = tech["Level"], tech["MaxLevel"]
    if low:
        levels = str(low) if low == high else f"{low}–{high}"
        name["zh"] += f" {levels} 级"
        name["en"] += f" (Lv{levels})"
    return name


def _tags(tech: dict, group: str) -> list[str]:
    """按实际战斗功能、武器科技和黑雾物品归类，旧链接前缀不参与判断。"""
    tags = [group]
    # 1105 全息信标可影响中继站着陆。1801 至 1826 为武器、弹药与作战单位分支。
    combat_effect = any(61 <= code <= 86 for code in tech["UnlockFunctions"])
    if tech["ID"] == 1105 or 1801 <= tech["ID"] <= 1826 or 5201 in tech["Items"] or combat_effect:
        tags.append("黑雾")
    if tech["IsHiddenTech"]:
        tags.append("隐藏科技")
    if tech["MaxLevel"] == 10_000:
        tags.append("无限升级")
    return tags


def _properties(tech: dict, hashes: int, zh: dict, items: dict) -> list[dict]:
    """单列研究门槛与完成奖励，二者都不计入研究材料。"""
    properties = [
        {"label": "研究哈希", "value": hashes, "unit": "哈希"},
        {"label": "研究方式", "value": "机甲或研究站" if tech["IsLabTech"] else "仅机甲手动研究"},
    ]
    if tech["ID"] in _BLUEPRINT_REQUIREMENTS:
        key, count = _BLUEPRINT_REQUIREMENTS[tech["ID"]]
        properties.append({"label": "元数据产出前提", "value": f"{zh[key]}累计达到 {count}（不消耗）"})
    if tech["AddItems"]:
        awards = zip(tech["AddItems"], tech["AddItemCounts"], strict=True)
        properties.append({"label": "研究奖励", "value": "、".join(f"{items[i]} × {n}" for i, n in awards)})
    if "$LKEY_" in zh[tech["Desc"]]:
        properties.append({"label": "按键说明", "value": "使用游戏默认键位"})
    return properties


def _relations(tech: dict, hashes: int, techs: dict, slugs: dict, item_keys: dict, recipe_keys: dict) -> list[dict]:
    """按原版科技节点整级算料。PreItem 是显示条件，PropertyOverrideItems 用于元数据直接解锁。"""
    relations = []
    for item_id, points in zip(tech["Items"], tech["ItemPoints"], strict=True):
        quantity, remainder = divmod(hashes * points, _POINTS_PER_ITEM)
        # 前端从首级整件数等比换算任意等级，不能让非整件的新原型在首级被截断。
        if remainder or quantity <= 0:
            raise ValueError(f"科技 {tech['ID']} 的物品 {item_id} 消耗无法按整件表示")
        relations.append({"type": "ingredient", "target": item_keys[item_id], "quantity": quantity, "unit": "个"})
    for item_id in tech["PreItem"]:
        relations.append({"type": "requiredItem", "target": item_keys[item_id]})
    for field, kind in (("PreTechs", "prerequisite"), ("PreTechsImplicit", "implicitPrerequisite")):
        for previous in tech[field]:
            if previous == _ROOT:
                continue
            relation = {"type": kind, "target": f"technology:{slugs[previous]}"}
            # PreTechsMax 同时约束显性与隐性前置，所需级数取自前置原型。
            if tech["PreTechsMax"]:
                relation["level"] = techs[previous]["MaxLevel"]
            relations.append(relation)
    for recipe_id in tech["UnlockRecipes"]:
        relations.append({"type": "unlocks", "target": recipe_keys[recipe_id]})
    return relations


def build_technologies(
    dump: Path,
    item_keys: dict[int, str],
    recipe_keys: dict[int, str],
    icon_map: dict[str, dict],
    version: str,
    source: str,
) -> list[dict]:
    """读取同一版原版提取结果，按原型顺序生成可研究科技。缺失引用时中止，不生成悬空链接。"""
    def read(name: str):
        return json.loads((dump / name).read_text(encoding="utf-8"))

    ids = json.loads(Path(__file__).with_name("technology-ids.json").read_text(encoding="utf-8"))
    zh, en = read("prototype-zh.json"), read("prototype-en.json")
    rows = read("items.json")
    items = {row["ID"]: zh.get(row["Name"], row["Name"]) for row in rows}
    item_tags = {row["IconTag"]: items[row["ID"]] for row in rows if row["IconTag"]}

    techs = {}
    for row in read("technologies.json"):
        if row["ID"] == _ROOT or row["IsObsolete"] or not row["Published"]:
            continue
        if row["ID"] in techs:
            raise ValueError(f"重复的科技原型 {row['ID']}")
        techs[row["ID"]] = row
    slugs = {i: ids.get(str(i), {}).get("id", f"tech-{i}") for i in techs}
    if len(set(slugs.values())) != len(slugs):
        raise ValueError("科技链接重复，请检查 technology-ids.json")

    entries = []
    for order, (game_id, tech) in enumerate(techs.items()):
        # TechProto.GetHashNeeded 使用绝对等级。起始级并不总是 1，常数项也可能为负。
        level, maximum = tech["Level"], tech["MaxLevel"]
        base, linear, quadratic = tech["HashNeeded"], tech["LevelCoef1"], tech["LevelCoef2"]
        hashes = base + linear * level + quadratic * level * level
        if not 0 <= level <= maximum or hashes <= 0:
            raise ValueError(f"科技 {game_id} 的等级或研究哈希无效")
        group = "科技研究" if game_id < 2000 else "升级研究"
        aliases = [str(game_id), *ids.get(str(game_id), {}).get("aliases", [])]
        entry = {
            "id": slugs[game_id],
            "gameId": game_id,
            "kind": "technology",
            "name": _names(tech, zh, en, item_tags),
            "aliases": aliases,
            "description": _plain_text(zh[tech["Desc"]], item_tags),
            "effect": _effect(tech, zh, item_tags, items),
            "tags": _tags(tech, group),
            "group": group,
            "order": order,
            "iconKey": tech["IconPath"],
            "icon": icon_map[tech["IconPath"]],
            "properties": _properties(tech, hashes, zh, items),
            "gameVersion": version,
            "source": source,
            "relations": _relations(tech, hashes, techs, slugs, item_keys, recipe_keys),
        }
        if level > 0:
            entry["research"] = {
                "level": level,
                "maxLevel": maximum,
                "hashBase": base,
                "hashCoef1": linear,
                "hashCoef2": quadratic,
            }
        entries.append(entry)
    return entries
