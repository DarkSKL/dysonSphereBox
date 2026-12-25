"""从本机 Steam 原版生成客户端离线图鉴。只读游戏目录和已提取快照，整包校验通过后写入。"""

import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

from achievements import generate as generate_achievements
from atlas import SPRITE, make_atlas
from catalog import build_items, build_keys, build_recipes
from equipment import build_equipment
from relations import link_and_validate
from resources import build_resources, link_production
from technologies import build_technologies
from vanilla import HERE, LOCK, SOURCE, load_vanilla, read_json


ROOT = HERE.parents[1]
DATA = ROOT / "frontend/src/data/encyclopedia"
PUBLIC = ROOT / "frontend/public/encyclopedia-icons"


def extract(game, dump):
    """直接复用量化和工厂统计提取器，所有中间文件留在临时目录中。"""
    subprocess.run([sys.executable, "-B", HERE.parent / "quant/extract-vanilla.py", game, dump], check=True)
    subprocess.run([sys.executable, "-B", HERE.parent / "factory/extract-statistics-facts.py",
                    "--game-dir", game, "--out", dump / "power.json"], check=True)


def write_shards(stage, shards, achievement_count):
    """一条一行便于复核。时间取已锁定的快照生成时间，输出不含本机路径或运行时钟。"""
    for kind, entries in shards.items():
        rows = ",\n".join("  " + json.dumps(e, ensure_ascii=False, allow_nan=False, separators=(",", ":"))
                          for e in entries)
        (stage / f"{kind}.json").write_text("[\n" + rows + "\n]\n", encoding="utf-8", newline="\n")

    files = {kind: f"{kind}.json" for kind in shards}
    checksums = {name: hashlib.sha256((stage / name).read_bytes()).hexdigest()
                 for name in [*files.values(), "achievements.json", "icons.webp"]}
    source = {"name": SOURCE, **{key: LOCK[key] for key in ("gameVersion", "steamBuildId", "resourcesSha256")},
              "usedFor": ["物品与建筑", "配方", "科研与升级", "资源来源", "设备参数", "成就", "中英文文本", "实体图标"]}
    manifest = {
        "schemaVersion": 2,
        "datasetVersion": f'dsp-{LOCK["gameVersion"]}-{LOCK["steamBuildId"]}',
        "gameVersion": LOCK["gameVersion"],
        "generatedAt": LOCK["snapshotAt"],
        "sources": [source],
        "shards": files,
        "counts": {**{key: len(rows) for key, rows in shards.items()}, "achievement": achievement_count},
        "sprite": SPRITE,
        "checksums": checksums,
    }
    (stage / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n",
                                         encoding="utf-8", newline="\n")
    return manifest


def generate(game, dump, stage):
    """构造完整分片并交叉检查引用。成就、科技、设备各自维护专属规则。"""
    src = load_vanilla(game, dump)
    identities = {int(k): v for k, v in read_json(HERE, "item-ids").items()}
    item_keys, recipe_keys = build_keys(src["items"], src["recipes"], identities)
    icons = make_atlas(src["icons"], src["items"], identities, stage / "icons.webp")
    items = build_items(src, icons, identities, item_keys, build_equipment(game, dump))
    link_production(src, items, item_keys)
    shards = {kind: [e for e in items.values() if e["kind"] == kind] for kind in ("building", "item")}
    shards["recipe"] = build_recipes(src, icons, items, item_keys, recipe_keys)
    shards["technology"] = build_technologies(dump, item_keys, recipe_keys, icons, LOCK["gameVersion"], SOURCE)
    shards["resource"] = build_resources(src, icons, items, item_keys)
    count = generate_achievements(game, stage, item_keys)
    achievements = read_json(stage, "achievements")
    if count != len(achievements):
        raise ValueError("成就数量与输出不一致")
    link_and_validate(src, shards, achievements, icons)
    return write_shards(stage, shards, count)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--game-dir", type=Path, required=True, help="Steam 游戏安装目录")
    parser.add_argument("--dump-dir", type=Path, help="复用已有的完整提取目录，省略时自动临时提取")
    parser.add_argument("--check", action="store_true", help="只校验现有产物是否可复现，不写入前端")
    args = parser.parse_args()
    game = args.game_dir.resolve()
    scratch = ROOT / ".local/ency-main"
    scratch.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=scratch) as directory:
        stage = Path(directory)
        dump = args.dump_dir.resolve() if args.dump_dir else stage / "dump"
        if not args.dump_dir:
            extract(game, dump)
        manifest = generate(game, dump, stage)
        changed = []
        # 输出固定文件清单，避免覆盖同目录下手写的组件、分类图标和其他协作文件。
        for name in [*manifest["checksums"], "manifest.json"]:
            target = (PUBLIC if name == "icons.webp" else DATA) / name
            source = stage / name
            if target.is_file() and source.read_bytes() == target.read_bytes():
                continue
            changed.append(name)
            if not args.check:
                source.replace(target)
        print(manifest["datasetVersion"], manifest["counts"])
        if args.check and changed:
            raise SystemExit("图鉴产物与原版生成结果不一致：" + ", ".join(changed))
        print("已更新 " + ", ".join(changed) if changed else "所有产物均与本次生成结果一致")


if __name__ == "__main__":
    main()
