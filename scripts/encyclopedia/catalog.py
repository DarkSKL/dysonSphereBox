"""按游戏原型建立物品、建筑和配方，链接用稳定字符串，数值和名称只取原版。"""

from vanilla import SOURCE, clean


# 共用产物及联产配方不能用首个产物推断旧链接。其他配方沿用产物的 ID。
SPECIAL_RECIPES = {
    16: "plasma-refining", 29: "casimir-crystal-advanced", 32: "graphene-advanced",
    35: "carbon-nanotube-advanced", 54: "organic-crystal-original", 58: "x-ray-cracking",
    61: "diamond-advanced", 62: "crystal-silicon-advanced", 69: "photon-combiner-advanced",
    74: "mass-energy-storage", 79: "space-warper-advanced", 100: "particle-container-advanced",
    115: "deuterium-fractionation", 121: "reforming-refine",
}
METHODS = {1: "冶炼", 2: "化工", 3: "精炼", 4: "制造", 5: "粒子对撞", 8: "分馏", 15: "矩阵合成"}


def build_keys(items, recipes, identities):
    """为科技、成就和正反关系提供相同的整数编号到完整键的映射。"""
    item_keys = {}
    for row in items:
        kind = "building" if row["CanBuild"] else "item"
        item_keys[row["ID"]] = f'{kind}:{identities[row["ID"]]["id"]}'
    recipe_keys = {}
    for row in recipes:
        rid = row["ID"]
        if bool(row["Explicit"]) != (rid in SPECIAL_RECIPES):
            raise ValueError(f"请核对独立配方的稳定 ID：{rid}")
        slug = SPECIAL_RECIPES.get(rid, identities[row["Results"][0]]["id"])
        recipe_keys[rid] = f"recipe:{slug}"
    for keys in (item_keys, recipe_keys):
        if len(set(keys.values())) != len(keys):
            raise ValueError("存在重复的图鉴 ID")
    return item_keys, recipe_keys


def item_group(row):
    """分类用建造栏和物品类型，满蓄电器无建造栏。特别处理研究栏中的高阶生产设施。"""
    key = row["ID"]
    if row["CanBuild"]:
        if key in (2207, 2209, 2210):
            return "电力设施"
        if key in (2318, 2319):
            return "生产设施"
        return {
            1: "电力设施", 2: "采集设施", 3: "运输仓储", 4: "运输仓储",
            5: "生产设施", 6: "物流设施", 7: "战斗防御", 8: "科研与戴森球", 9: "地基与标记",
        }[row["BuildIndex"] // 100]
    if row["AmmoType"] or key in (1128, 1129, 1130):
        return "弹药与爆破物"
    if row["CraftType"]:
        return "战斗单位"
    if row["IsFluid"]:
        return "流体"
    if key in (1801, 1802, 1803, 1804, 1030, 1031, 1141, 1142, 1143):
        return "燃料与增产剂"
    return {
        1: "矿物与自然资源", 2: "材料", 3: "组件", 4: "戴森球建造",
        5: "物流载具", 10: "黑雾残骸", 11: "科研矩阵",
    }[row["Type"]]


def make_entry(src, icons, key, order, group, path, name, description, *, game_id=None,
               aliases=(), combat=False):
    """统一分片结构。原型名称有时是内部旧称，仅保留为别名。"""
    kind, slug = key.split(":")
    names = {lang: clean(src[lang][name]) for lang in ("zh", "en")}
    search = ([str(game_id)] if game_id is not None else []) + list(aliases)
    row = {
        "kind": kind, "id": slug, "name": names,
        "aliases": [s for s in dict.fromkeys(search) if s and s not in names.values()],
        "description": clean(description), "group": group, "tags": [group] + (["黑雾"] if combat else []),
        "order": order, "iconKey": path, "icon": icons[path],
        "properties": [], "gameVersion": src["manifest"]["gameVersion"],
        "source": SOURCE, "relations": [],
    }
    if game_id is not None:
        row["gameId"] = game_id
    return row


def build_items(src, icons, identities, item_keys, equipment):
    """堆叠和燃料参数按物品原型读取。普通物资即使也能从残骸回收，仍归原本用途。"""
    dark_drops = {e["ID"] for e in src["items"] if e["Type"] == 10}
    dark_products = {p for r in src["recipes"] if dark_drops.intersection(r["Items"]) for p in r["Results"]}
    entries = {}
    for row in src["items"]:
        key = row["ID"]
        group = item_group(row)
        combat = group in ("战斗防御", "弹药与爆破物", "战斗单位") or key in dark_drops or key in dark_products
        # 沙土没有单独的物品说明。两种直接生产的物品在设备面板另有模式说明。
        if key == 1099:
            description = src["zh"]["沙土面板描述"].partition("。")[2]
        else:
            description = src["zh"][row["Description"]]
            mode = {2207: "能量枢纽充电提示", 1208: "光子生成提示"}.get(key)
            if mode:
                description += "\n" + src["zh"][mode]
        entry = make_entry(
            src, icons, item_keys[key], row["GridIndex"] or 1999, group, row["IconPath"],
            row["Name"], description, game_id=key, combat=combat,
            aliases=[row["Name"], *identities[key].get("aliases", [])],
        )
        props = entry["properties"]
        # 沙土是地形计数，原型内部的 1000000 不代表背包格容量。
        if key != 1099:
            props.append({"label": "堆叠上限", "value": row["StackSize"], "unit": "个"})
        if row["HeatValue"]:
            props.append({"label": "燃料热值", "value": row["HeatValue"], "unit": "J"})
        props.extend(equipment.get(key, []))
        entries[key] = entry
    return entries


def build_recipes(src, icons, items, item_keys, recipe_keys):
    """严格保留输入、联产、回流与原版顺序。分馏用单次尝试和基础概率，绝不计固定耗时。"""
    output = []
    for row in src["recipes"]:
        rid, method = row["ID"], row["Type"]
        product = items[row["Results"][0]]
        # 非独立配方的图标和说明继承产物。推进器的配方键在 base.txt 中是 UI 标签。
        entry = make_entry(
            src, icons, recipe_keys[rid], row["GridIndex"], METHODS[method],
            row["IconPath"] or product["iconKey"], row["Name"] if rid != 20 else "推进器2",
            src["zh"][row["Description"]] if row["Description"] else product["description"],
            game_id=rid, combat="黑雾" in product["tags"],
            aliases=[row["Name"], *(product["aliases"][1:] if not row["Explicit"] else [])],
        )
        counts = row["ItemCounts"]
        if method == 8:
            if (row["Items"], counts, row["Results"], row["ResultCounts"], row["TimeSpend"]) != (
                [1120], [100], [1121], [1], 1
            ):
                raise ValueError("重氢分馏的概率编码已发生变化")
            entry["probability"] = 1 / counts[0]
            entry["description"] += clean(src["zh"]["I分馏塔"]).partition("。")[2]
            counts = [1]
        else:
            entry["properties"].append({"label": "基础耗时", "value": row["TimeSpend"] / 60, "unit": "s"})
        entry["properties"].append({"label": "手动制作", "value": "可以" if row["Handcraft"] else "不可"})
        for field, ids, amounts in (
            ("ingredient", row["Items"], counts), ("product", row["Results"], row["ResultCounts"]),
        ):
            for key, quantity in zip(ids, amounts, strict=True):
                entry["relations"].append({"type": field, "target": item_keys[key], "quantity": quantity, "unit": "个"})
        for producer in src["factories"][method]:
            entry["relations"].append({"type": "producer", "target": item_keys[producer]})
        output.append(entry)
    return output
