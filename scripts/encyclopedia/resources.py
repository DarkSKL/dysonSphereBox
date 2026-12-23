"""从矿脉、行星主题、地表采集和敌人掉落表生成来源。可变产量不当成定量合成。"""

from collections import defaultdict

from catalog import make_entry
from vanilla import clean


# 矿脉 ID 与产品 ID 分属两套原型。这里只保留客户端已使用的矿脉链接。
VEIN_IDS = {
    1: "iron-vein", 2: "copper-vein", 3: "silicium-vein", 4: "titanium-vein",
    5: "stone-vein", 6: "coal-vein", 7: "crude-oil-seep", 8: "fire-ice-vein",
    9: "kimberlite-vein", 10: "fractal-silicon-vein", 11: "organic-crystal-vein",
    12: "optical-grating-crystal-vein", 13: "spiniform-stalagmite-crystal-vein",
    14: "unipolar-magnet-vein",
}


def build_resources(src, icons, items, item_keys):
    """图标取代表产物，保留实际可能获得的全部产物和对应设备。"""
    zh = src["zh"]
    raw = {row["ID"]: row for row in src["items"]}
    output = []

    def add(slug, name, group, image_id, products, description, machines=(), aliases=()):
        entry = make_entry(
            src, icons, f"resource:{slug}", len(output), group, raw[image_id]["IconPath"],
            name, description, aliases=aliases, combat=name == "黑雾残骸",
        )
        for product in products:
            entry["relations"].append({"type": "product", "target": item_keys[product]})
        for producer in machines:
            entry["relations"].append({"type": "producer", "target": item_keys[producer]})
        output.append(entry)

    for vein in src["veins"]:
        product = vein["MiningItem"]
        source = raw[product]["MiningFrom"]
        if source.removesuffix("（珍奇）") != vein["Name"]:
            raise ValueError(f"矿脉与产物采集来源不符：{vein['Name']}")
        add(VEIN_IDS[vein["ID"]], vein["Name"], "矿脉资源", product, [product],
            zh[vein["Description"]], [2307] if product == 1007 else [2301, 2316], [source])

    # 同一类巨星可有多个主题，各主题的采集速度不同。只列出可采集种类。
    waters, gases, vegetation_ids = set(), defaultdict(dict), set()
    for theme in src["themes"]:
        if theme["WaterItemId"] > 0:
            waters.add(theme["WaterItemId"])
        if theme["GasItems"]:
            gases[theme["DisplayName"]].update(dict.fromkeys(theme["GasItems"]))
        for index in range(6):
            vegetation_ids.update(theme[f"Vegetables{index}"])
    for product in sorted(waters):
        slug = {1000: "ocean", 1116: "sulphuric-acid-vein"}[product]
        add(slug, raw[product]["MiningFrom"], "海洋资源", product, [product],
            items[product]["description"].split("。")[0] + "。", [2306])
    for name, products in gases.items():
        if name == "气态巨星":
            add("gas-giant", name, "气态行星", 1121, products,
                clean(zh["气巨星介绍1"]).splitlines()[-1], [2105], ["气巨星", "气态巨星轨道"])
        elif name == "冰巨星":
            add("ice-giant", name, "气态行星", 1011, products,
                clean(zh["冰巨星介绍6"]).splitlines()[0], [2105])
        else:
            raise ValueError(f"未登记的巨星主题：{name}")

    # 只采纳当前主题内可生成的地表对象，排除旧树木、装饰物及开局飞船残骸。
    surface = defaultdict(set)
    for row in src["vegetation"]:
        if row["ID"] not in vegetation_ids or not row["MiningItem"]:
            continue
        name = "岩石" if row["Type"] in (0, 9) else "树木" if "树" in row["Name"] else "植物"
        for key, amount, chance in zip(row["MiningItem"], row["MiningCount"], row["MiningChance"], strict=True):
            if amount > 0 and chance > 0:
                surface[name].add(key)
    for name, slug, image_id in (("树木", "trees", 1030), ("植物", "plants", 1031), ("岩石", "rocks", 1005)):
        add(slug, name, "地表采集", image_id, sorted(surface[name]),
            zh["顾问字幕7"].split("。")[0] + "。")

    drops = [key for key, row in raw.items() if row["EnemyDropCount"] > 0 and row["EnemyDropMask"]]
    add("dark-fog-debris", "黑雾残骸", "战斗掉落", 5201, drops,
        zh["I战场分析基站"].split("除此之外，")[-1], aliases=["黑雾掉落"])
    return output


def link_production(src, items, item_keys):
    """直接生产路径不伪造配方和耗时。分馏仍保留原版概率配方。"""
    buildings = {e["Name"]: e["ID"] for e in src["items"] if e["CanBuild"]}
    for row in src["items"]:
        if row["ProduceFrom"]:
            key, producer = row["ID"], buildings[row["ProduceFrom"]]
            items[key]["relations"].append({"type": "producer", "target": item_keys[producer]})
            items[producer]["relations"].append({"type": "product", "target": item_keys[key]})
    # 游戏对地基使用高地、低地两种规则，不存在固定数量的沙土配方。
    items[1099]["relations"].append({"type": "obtainedFrom", "target": item_keys[1131]})
    items[1131]["relations"].append({"type": "product", "target": item_keys[1099]})
