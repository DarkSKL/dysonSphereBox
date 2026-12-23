"""读取并校验原版提取目录，从同一份游戏资源补齐生产设备和采集途径。"""

import hashlib
import json
import re
import runpy
from pathlib import Path

import UnityPy
from UnityPy.helpers.TypeTreeGenerator import TypeTreeGenerator

from atlas import checked_icons


HERE = Path(__file__).resolve().parent
SOURCE = "戴森球计划原版"
LOCK = json.loads((HERE / "source-lock.json").read_text("utf-8"))


def read_json(directory, name):
    return json.loads((directory / f"{name}.json").read_text("utf-8"))


def clean(text):
    """去除 Unity 富文本标记，省略需要玩家按键绑定才能显示的提示行。"""
    text = re.sub(r"<[^>]+>", "", text.replace(r"\r\n", "\n").replace(r"\n", "\n"))
    lines = [" ".join(line.split()) for line in text.splitlines() if "$LKEY_" not in line]
    result = "\n".join(line for line in lines if line)
    if re.search(r"\$\w+;|\{\d+[^}]*\}", result):
        raise ValueError(f"仍有未处理的游戏占位符：{result}")
    return result


def _strings(game, relative):
    """按原版提取器的分列规则读取本机文本，拒绝其他构建或自定义翻译。"""
    raw = (game / "Locale" / relative).read_bytes()
    if hashlib.sha256(raw).hexdigest() != LOCK["localeSha256"][relative]:
        raise ValueError(f"本机原版语言文件校验失败：{relative}")
    encoding = "utf-16" if raw.startswith((b"\xff\xfe", b"\xfe\xff")) else "utf-8-sig"
    strings = {}
    for line in raw.decode(encoding).splitlines():
        parts = line.split("\t", 3)
        if len(parts) == 4 and parts[3]:
            strings[parts[0]] = parts[3]
    return strings


def locale(game, dump, language, number):
    """原油、沙土、海洋等译文位于 base.txt。科技模块也会读取快照，须先核对全表。"""
    prototype = _strings(game, f"{number}/prototype.txt")
    if prototype != read_json(dump, f"prototype-{language}"):
        raise ValueError(f"原型译文与本机原版不一致：prototype-{language}.json")
    return _strings(game, f"{number}/base.txt") | prototype


def _factories(assets, extractor, items, models):
    """用设备预制件绑定生产配方类别。实验室的合成模式对应矩阵配方。"""
    factories = {}
    for item in items:
        if not item["CanBuild"] or not item["ModelIndex"]:
            continue
        prefab = assets.game_object(models[item["ModelIndex"]]["PrefabPath"])
        for node in assets.walk(prefab):
            for ref in node["go"].m_Component:
                obj = getattr(ref, "component", ref).deref()
                if obj.type != assets.T.MonoBehaviour:
                    continue
                # 沿用工厂统计提取器的脚本引用解析，避免解析无关组件。
                reader = extractor.Reader(obj.get_raw_data())
                reader.p = 16
                script = assets.resolve({"m_FileID": reader.i32(), "m_PathID": reader.i64()})
                name = script.read_typetree()["m_Name"]
                if name in ("AssemblerDesc", "FractionatorDesc"):
                    recipe_type = obj.read_typetree()["recipeType"]
                elif name == "LabDesc":
                    recipe_type = 15
                else:
                    continue
                factories.setdefault(recipe_type, []).append(item["ID"])
    return factories


def load_vanilla(game, dump):
    """提取目录只读。校验已核对的版本、构建、资源指纹及三张原型表，阻止混用旧快照。"""
    manifest = read_json(dump, "manifest")
    power = read_json(dump, "power")["source"]
    extractor = runpy.run_path(str(HERE.parent / "factory/extract-infrastructure-facts.py"))["load_extractor"]()
    data = game / "DSPGAME_Data"
    actual = {
        "gameVersion": extractor.game_version(game),
        "steamBuildId": extractor.steam_build_id(game, None)[0],
        "resourcesSha256": extractor.sha256_of(data / "resources.assets"),
    }
    if any(actual != {k: source[k] for k in actual} for source in (LOCK, manifest, power)):
        raise ValueError("游戏、原型、设备参数与 source-lock.json 的版本或资源校验值不一致")
    if power["assemblySha256"] != extractor.sha256_of(data / "Managed/Assembly-CSharp.dll"):
        raise ValueError("设备参数的程序集校验值不一致")

    assets = extractor.Assets(UnityPy, str(data))
    assets.env.typetree_generator = TypeTreeGenerator(assets.files["resources.assets"].unity_version)
    assets.env.typetree_generator.load_local_game(str(game))

    def table(name):
        ptr = assets.container[f"prototypes/{name}protoset"][0]
        return assets.resolve(ptr).read_typetree()["dataArray"]

    tables = {}
    for key, name in (("items", "item"), ("recipes", "recipe"), ("technologies", "tech")):
        rows = read_json(dump, key)
        if rows != table(name) or len(rows) != manifest["counts"][key] or len({e["ID"] for e in rows}) != len(rows):
            raise ValueError(f"原型数据与本机游戏不符：{key}")
        tables[key] = rows
    paths = {e["IconPath"] for rows in tables.values() for e in rows if e["IconPath"]}
    if manifest["missingIcons"] or paths != set(manifest["icons"]):
        raise ValueError("原型图标清单不完整")
    models = {row["ID"]: row for row in table("model")}
    return {
        **tables, "manifest": manifest,
        "zh": locale(game, dump, "zh", "2052"), "en": locale(game, dump, "en", "1033"),
        "icons": checked_icons(assets, dump, manifest["icons"]),
        "veins": table("vein"), "themes": table("theme"), "vegetation": table("vege"),
        "factories": _factories(assets, extractor, tables["items"], models),
    }
