"""用原版图标制作客户端共用图集，保留蓝图绘制和量化工具引用的固定格。"""

from pathlib import Path

from PIL import Image


CELL = 64
COLUMNS = 23
SIZE = CELL * COLUMNS
SPRITE = {"width": SIZE, "height": SIZE, "cell": CELL, "path": "/encyclopedia-icons/icons.webp"}
DISABLED = 22 * COLUMNS + 14  # 量化工具的禁用增产剂标记，固定在 (896, 1408)。


def checked_icons(assets, dump, icons):
    """清单里的路径、解码尺寸和 RGBA 必须与本机原版逐一相符，避免同名错图进入图集。"""
    images = {}
    for key, relative in sorted(icons.items()):
        path = (dump / relative).resolve()
        if relative != f"icons/{key.lower()}.png" or not path.is_relative_to(dump / "icons"):
            raise ValueError(f"原版图标路径无效：{key}")
        # 与 extract-vanilla.py 相同，取 ResourceManager 容器中该路径的最后一个引用。
        obj = assets.resolve(assets.container[key.lower()][-1])
        original = obj.read().image.convert("RGBA")
        with Image.open(path) as source:
            if source.size != original.size or source.convert("RGBA").tobytes() != original.tobytes():
                raise ValueError(f"图标与本机原版不一致：{key}")
        images[key] = original
    return images


def make_atlas(icons, items, identities, destination):
    """保留物品原有坐标，其他图标按资源路径排序。禁止空白、重复占位或溢出。"""
    slots = {row["IconPath"]: identities[row["ID"]]["cell"] for row in items}
    occupied = set(slots.values()) | {DISABLED}
    capacity = COLUMNS ** 2
    if (len(slots) != len(items) or len(occupied) != len(slots) + 1
            or min(occupied) < 0 or max(occupied) >= capacity or len(icons) >= capacity):
        raise ValueError("图标占位重复或图集容量不足，请检查 item-ids.json 与图集尺寸")
    free = (j for j in range(capacity) if j not in occupied)
    sheet = Image.new("RGBA", (SIZE, SIZE))

    def place(image, slot):
        x, y = slot % COLUMNS * CELL, slot // COLUMNS * CELL
        if not image.getbbox():
            raise ValueError(f"图集格号 {slot} 的原图为空")
        # 提取器输出的 Sprite 已裁去透明边，按原宽高比居中，不能直接拉伸为正方形。
        image.thumbnail((CELL, CELL), Image.Resampling.LANCZOS)
        sheet.paste(image, (x + (CELL - image.width) // 2, y + (CELL - image.height) // 2))
        return {"x": x, "y": y}

    result = {}
    for key, image in icons.items():
        result[key] = place(image, slots[key] if key in slots else next(free))
    public = Path(__file__).resolve().parents[2] / "frontend/public"
    with Image.open(public / "quant-icons/proliferator-mk1-disabled.png") as disabled:
        place(disabled.convert("RGBA"), DISABLED)
    sheet.save(destination, lossless=True, exact=True)
    return result
