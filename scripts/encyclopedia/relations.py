"""补齐物品和科技的反向链接，在发布分片前核对整包引用及原版解锁关系。"""

import re


# 只为实际消耗建立用途索引。隐藏科技的持有门槛和设备本身都不计入原料。
INVERSE = {
    ("recipe", "ingredient"): "usedBy",
    ("recipe", "product"): "recipe",
    ("resource", "product"): "obtainedFrom",
    ("technology", "ingredient"): "researchUse",
    ("technology", "unlocks"): "prerequisite",
}


def link_and_validate(src, shards, achievements, icons):
    """保持 TechProto 给出的正向关系、前置等级与研究参数，不从产物或技术名猜测解锁。"""
    catalog = {}
    for kind, entries in shards.items():
        for entry in entries:
            key = f'{kind}:{entry["id"]}'
            if key in catalog or entry["kind"] != kind or entry["gameVersion"] != src["manifest"]["gameVersion"]:
                raise ValueError(f"重复或版本不匹配的条目：{key}")
            if entry["icon"] != icons[entry["iconKey"]]:
                raise ValueError(f"原版图标与位置不匹配：{key}")
            if len({p["label"] for p in entry["properties"]}) != len(entry["properties"]):
                raise ValueError(f"同名属性：{key}")
            for value in (*entry["name"].values(), entry["description"], entry.get("effect", "")):
                if re.search(r"<[^>]+>|\$\w+;|\{\d+[^}]*\}|\\[a-zA-Z]", value):
                    raise ValueError(f"文本中存在未处理标记：{key}")
            catalog[key] = entry

    for key, entry in catalog.items():
        for rel in entry["relations"]:
            target, kind = rel["target"], rel["type"]
            if target not in catalog or target == key:
                raise ValueError(f"无效关系：{key} → {target}")
            if "quantity" in rel and (rel["quantity"] <= 0 or not rel["unit"]):
                raise ValueError(f"无效数量：{key} → {target}")
            if reverse := INVERSE.get((entry["kind"], kind)):
                catalog[target]["relations"].append({"type": reverse, "target": key})

    for key, entry in catalog.items():
        relations = {(r["type"], r["target"]) for r in entry["relations"]}
        if len(relations) != len(entry["relations"]):
            raise ValueError(f"重复的引用：{key}")
        if entry["kind"] in ("item", "building") and not any(
            kind in ("recipe", "obtainedFrom", "producer") for kind, _ in relations
        ):
            raise ValueError(f"条目没有可核实的获取途径：{key}")

    for achievement in achievements:
        for target in achievement.get("related", []):
            if target not in catalog:
                raise ValueError(f"成就 {achievement['id']} 指向不存在的条目：{target}")

    expected = {(t["ID"], rid) for t in src["technologies"] for rid in t["UnlockRecipes"]}
    forward = {(t["gameId"], catalog[r["target"]]["gameId"])
               for t in shards["technology"] for r in t["relations"] if r["type"] == "unlocks"}
    reverse = {(catalog[r["target"]]["gameId"], recipe["gameId"])
               for recipe in shards["recipe"] for r in recipe["relations"] if r["type"] == "prerequisite"}
    if expected != forward or expected != reverse:
        raise ValueError("科技解锁或配方前置与原版 UnlockRecipes 不符")
    basic = {r["gameId"] for r in shards["recipe"]} - {rid for _, rid in expected}
    if len(expected) != 155 or basic != {1, 2, 3, 4, 5, 6, 50}:
        raise ValueError(f"请复核版本更新后的解锁表与基础配方：{sorted(basic)}")
