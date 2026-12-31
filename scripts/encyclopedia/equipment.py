"""开发期只读生成图鉴的建筑与装备属性。调用 build_equipment(game, dump) 即可。

按 ItemProto.DescFields 和 GetPropValue 的口径展示原版基础值，额外补充可核实的
设备容量和有条件的发电参数。不读存档，不叠加科研或喷涂。堆叠和热值归主生成器。
"""

import json
import runpy
import struct
from pathlib import Path


# 0.10.35.29659 的 Assembly-CSharp.dll。更换构建后须复核下方标注的方法，再更新指纹。
_ASSEMBLY_SHA256 = "35475698c4f8212fb67e2345f1c4427c3e6953be0ab3d049cd5af61fca6df67c"
_TICKS = 60
_COMPONENTS = {
    "PowerDesc", "BeltDesc", "InserterDesc", "SlotConfig", "StorageDesc", "TankDesc",
    "DispenserDesc", "StationDesc", "AssemblerDesc", "LabDesc", "MinerDesc", "EjectorDesc",
    "SiloDesc", "TurretDesc", "AmmoDesc", "UnitDesc", "BeaconDesc", "FieldGeneratorDesc",
    "BattleBaseDesc", "ConstructionModuleDesc", "PilerDesc", "SpraycoaterDesc", "FractionatorDesc",
}


def _load_assets(game: Path, source: dict, items: list[dict]):
    """复用工厂脚本的资源索引、模型表和层级遍历，按原版类型树读取设备字段。"""
    import UnityPy
    from UnityPy.helpers.TypeTreeGenerator import TypeTreeGenerator

    path = Path(__file__).resolve().parents[1] / "factory" / "extract-infrastructure-facts.py"
    reader = runpy.run_path(str(path))["load_extractor"]()
    data = game / "DSPGAME_Data"
    if source["assemblySha256"] != _ASSEMBLY_SHA256 or (
        reader.sha256_of(data / "Managed/Assembly-CSharp.dll") != _ASSEMBLY_SHA256
    ):
        raise ValueError("游戏程序集与已核对的设备参数版本不符，请复核原版换算规则")
    if reader.sha256_of(data / "resources.assets") != source["resourcesSha256"]:
        raise ValueError("游戏资源与图鉴提取文件不匹配")

    assets = reader.Assets(UnityPy, str(data))
    version = assets.files["resources.assets"].unity_version
    assets.env.typetree_generator = TypeTreeGenerator(version)
    assets.env.typetree_generator.load_local_game(str(game))
    table = assets.resolve(assets.container["prototypes/itemprotoset"][0]).read_typetree()
    if table["dataArray"] != items:
        raise ValueError("物品参数与原版物品原型表不一致")
    _, _, models = reader.parse_model_proto_set(assets.raw_of("prototypes/modelprotoset"))
    config = assets.resolve(assets.container["configs/free mode config"][0]).read_typetree()
    return assets, {model["ID"]: model for model in models}, config


def _components(assets, model: dict) -> dict:
    """只读数值组件。和工厂提取器一样，从脚本引用辨认类型，跳过美术及动画组件。"""
    prefab = assets.game_object(model["PrefabPath"])
    if prefab is None:
        raise ValueError(f"模型 {model['ID']} 缺少预制体")
    result = {}
    for node in assets.walk(prefab):
        for ref in node["go"].m_Component:
            component = getattr(ref, "component", ref).deref()
            if component.type != assets.T.MonoBehaviour:
                continue
            file_id, path_id = struct.unpack_from("<iq", component.get_raw_data(), 16)
            script = assets.resolve({"m_FileID": file_id, "m_PathID": path_id})
            name = script.read_typetree()["m_Name"]
            if name not in _COMPONENTS:
                continue
            if name in result:
                raise ValueError(f"模型 {model['ID']} 的 {name} 重复")
            result[name] = component.read_typetree()
    return result


def _prop(label: str, value: int | float | str, unit: str = "") -> dict:
    if isinstance(value, float) and value.is_integer():
        value = int(value)
    return {"label": label, "value": value, **({"unit": unit} if unit else {})}


def _power(fields, power, components):
    """与 GetPropValue 的 5–14、38、39 对齐。保留 W、J，交给前端统一换算单位。"""
    if power is None:
        return
    if power["generator"]:
        watts = power["genEnergyPerTick"] * _TICKS
        variable = power["wind"] or power["photovoltaic"] or power["geothermal"] or power["gamma"]
        yield _prop("基础发电功率" if variable or power["fuelMask"] == 4 else "发电功率", watts, "W")
        if power["useFuelPerTick"]:
            efficiency = power["genEnergyPerTick"] / power["useFuelPerTick"]
            yield _prop("能量转化率", round(100 * efficiency, 1), "%")
        # PowerGeneratorComponent.EnergyCap_Fuel 和 MaxOutputCurrent_Gamma，均未喷涂。
        if power["fuelMask"] == 4:
            yield _prop("奇异湮灭燃料棒发电功率", watts * 2, "W")
        if power["gamma"]:
            yield _prop("无透镜发电上限", watts * 2.5, "W")
    if power["accumulator"] or power["exchanger"]:
        exchange = power["exchangeEnergyPerTick"]
        yield _prop("输入功率", (exchange or power["inputEnergyPerTick"]) * _TICKS, "W")
        yield _prop("输出功率", (exchange or power["outputEnergyPerTick"]) * _TICKS, "W")
        yield _prop("单个蓄电器容量" if exchange else "蓄电量", power["maxAcuEnergy"], "J")

    # 物流设施显示滑块上限。战场分析基站的额定功率和可调上限分列，见 UIBattleBaseWindow。
    work = power["workEnergyPerTick"] * _TICKS
    if 11 in fields:
        # 分馏塔超过每秒 30 个物品后，SetPCState 还会按集装后的实际流量增加能耗。
        yield _prop("基础工作功率" if "FractionatorDesc" in components else "工作功率", work, "W")
    if 38 in fields or "BattleBaseDesc" in components:
        yield _prop("最大充能功率", work * 5, "W")
    if 12 in fields:
        # 高频激光塔未锁定目标时，TurretComponent.SetPCState 直接取待机值。
        # 与 ItemProto.GetPropValue 第 12 项相同，按 60 逻辑帧/秒换算，不受渲染帧率影响。
        yield _prop("待机功率", power["idleEnergyPerTick"] * _TICKS, "W")
    node = components["PowerDesc"]
    if 13 in fields:
        yield _prop("连接长度", round(node["connectDistance"] - 0.5, 2), "m")
    if 14 in fields and node["coverRadius"] > 0:
        yield _prop("供电半径", round(node["coverRadius"] - 0.5, 2), "m")
    if "BeaconDesc" in components:
        yield _prop("信号半径", components["BeaconDesc"]["signalRadius"], "m")
    if "FieldGeneratorDesc" in components:
        yield _prop("储能容量", components["FieldGeneratorDesc"]["energyCapacity"], "J")
    if "BattleBaseDesc" in components:
        base = components["BattleBaseDesc"]
        module = components["ConstructionModuleDesc"]
        yield _prop("蓄电量", base["maxEnergyAcc"], "J")
        yield _prop("建造范围", module["buildRange"], "m")
        yield _prop("拾取范围", base["pickRange"], "m")
        yield _prop("建设无人机", module["droneCount"], "架")


def _production(fields, components, config):
    """复现 PrefabDesc.ReadPrefab 的周期量化，采矿、研究采用新游戏初始倍率。"""
    if 22 in fields:
        if "LabDesc" in components:
            speed = components["LabDesc"]["assembleSpeed"]
        else:
            speed = components["AssemblerDesc"]["speedf"]
        yield _prop("生产速度", round(speed * 10000) / 10000, "倍")
    if 33 in fields:
        rate = components["LabDesc"]["researchSpeed"] * _TICKS * config["techSpeed"]
        yield _prop("基础研究速度", rate, "Hash/s")
    if 19 in fields:
        miner = components["MinerDesc"]
        scale = config["miningSpeedScale"]
        # 原油产量由油井决定，矿机按每个矿脉计算，抽水站按整机计算。
        if miner["minerType"] == 3:
            yield _prop("基础开采倍率", scale, "倍")
        else:
            period = round(miner["periodf"] * 600000)
            rate = round(60 * 600000 / period * scale, 1)
            label = {1: "基础抽水速度", 2: "单矿脉基础开采速度"}[miner["minerType"]]
            yield _prop(label, rate, "个/分")
    if 34 in fields or 35 in fields:
        launcher = components["EjectorDesc" if 34 in fields else "SiloDesc"]
        rate = _TICKS * 60 / (launcher["chargeFrame"] + launcher["coldFrame"])
        yield _prop("弹射速度" if 34 in fields else "发射速度", round(rate, 2), "个/分")
    if "FractionatorDesc" in components:
        # UIFractionatorWindow 与 FractionatorComponent 按最多 30 个货物包/秒计算。
        yield _prop("未集装处理上限", 30, "个/秒")


def _logistics(fields, components, config):
    """运载量按未集装传送带、未升级分拣器和基础仓储容量显示。"""
    if 15 in fields:
        yield _prop("运输速度", components["BeltDesc"]["speed"] * _TICKS / 10, "个/秒")
    if 16 in fields or "StationDesc" in components:
        ports = len(components["SlotConfig"]["slotPoses"])
        if ports:
            yield _prop("传送带接口", ports, "个")
    if "PilerDesc" in components:
        # PilerComponent 合并两包同类货物，超过四层的部分留到下一次输出。
        yield _prop("最大输出集装", 4, "层")
    if "SpraycoaterDesc" in components:
        # SpraycoaterComponent 按剩余喷涂次数决定是否补料，一次补料可超过该阈值。
        yield _prop("自动补料阈值", components["SpraycoaterDesc"]["incCapacity"], "次")
    if 20 in fields:
        inserter = components["InserterDesc"]
        duration = round(inserter["sttf"] * 600000)
        if inserter["grade"] == 4:
            # GameHistoryData.SetForNewGame，未研究双向运送及额外集装层数。
            yield _prop("单程耗时", duration / 600000, "秒/格")
            yield _prop("初始装货上限", 2, "层")
            yield _prop("初始输出堆叠", 1, "层")
        else:
            yield _prop("往返速度", round(300000 / duration, 1), "往返/秒/格")
    if "StorageDesc" in components:
        storage = components["StorageDesc"]
        yield _prop("仓储空间", storage["rowCount"] * storage["colCount"], "格")
    if 30 in fields:
        yield _prop("流体容量", components["TankDesc"]["fluidStorageCount"], "个")
    if "DispenserDesc" in components:
        dispenser = components["DispenserDesc"]
        yield _prop("配送运输机上限", dispenser["maxCourierCount"], "架")
        yield _prop("蓄电量", dispenser["maxEnergyAcc"], "J")
        yield _prop("初始配送范围", config["dispenserDeliveryMaxAngle"], "°")
    if "StationDesc" in components:
        station = components["StationDesc"]
        yield _prop("单种物品基础容量", station["maxItemCount"], "个")
        # 采集器沿用物流站的预制体字段，但实际采集种类由星球资源决定，不自带运输队。
        if station["isCollector"]:
            yield _prop("基础采集速度", station["collectSpeed"] * config["miningSpeedScale"], "倍")
        elif not station["isVeinCollector"]:
            yield _prop("仓储物品种类", station["maxItemKinds"], "种")
            yield _prop("物流运输机上限", station["maxDroneCount"], "架")
            if station["isStellar"]:
                yield _prop("星际物流运输船上限", station["maxShipCount"], "艘")
            yield _prop("蓄电量", station["maxEnergyAcc"], "J")
    for field, vehicle in ((25, "Drone"), (26, "Ship"), (45, "Courier")):
        if field in fields:
            yield _prop("初始运载量", config[f"logistic{vehicle}Carries"], "个")
            if vehicle == "Ship":
                yield _prop("初始航行速度", config["logisticShipSailSpeed"], "m/s")
            else:
                yield _prop("初始飞行速度", config[f"logistic{vehicle}Speed"], "m/s")


def _shots_per_second(desc, suffix=""):
    """GetPropValue 49、63、66：一轮含多个炮口时，计入同轮相邻发射的间隔。"""
    count = desc["muzzleCount" + suffix]
    period = desc["roundInterval" + suffix] + desc["muzzleInterval" + suffix] * (count - 1)
    return round(desc["ROF" + suffix] * _TICKS * count / period, 2)


# 对应 ETurretType、VSLayerMask、EAmmoType 与原版中文本地化。
_WEAPONS = {
    1: "动能武器", 2: "能量武器", 3: "动能、爆破武器", 4: "能量武器",
    5: "爆破武器", 6: "能量武器", 7: "电磁武器",
}
_TARGETS = {15: "对地空", 240: "对天", 255: "对地空、对天"}
_AMMO = {1: "子弹", 3: "炮弹", 4: "能量胶囊", 5: "导弹", 6: "电磁胶囊"}
_DAMAGE = {1: "动能伤害", 3: "动能 50% + 爆破 50%", 4: "能量伤害", 5: "爆破伤害"}


def _combat(item, fields, components):
    """区分持续激光、使用弹药的防御塔、弹药本身与战斗单位的基础武器。"""
    ammo = item["AmmoType"]
    if 51 in fields:
        turret = components["TurretDesc"]
        yield _prop("防御塔类型", _WEAPONS[turret["type"]])
        yield _prop("目标类型", _TARGETS[turret["vsCaps"]])
        if 57 in fields:
            low, high = turret["minAttackRange"], turret["maxAttackRange"]
            yield _prop("对地防御范围", f"{low:g}–{high:g}" if low else high, "m")
        if 58 in fields:
            yield _prop("对天防御范围", turret["spaceAttackRange"], "m")
        if 50 in fields:
            # Shoot_Laser 每帧伤害为 100 × 倍率，游戏内部 100 点等于显示的 1 HP。
            yield _prop("基础秒伤", turret["damageScale"] * _TICKS, "HP/s")
        if 49 in fields:
            yield _prop("射击速度", _shots_per_second(turret), "发/秒")
        ammo = turret["ammoType"]
    if 52 in fields:
        yield _prop("弹药类型", _AMMO[ammo])
    if 47 in fields:
        yield _prop("弹药数量", item["HpMax"], "发")
        yield _prop("基础伤害", item["Ability"] / 100, "HP")
        yield _prop("伤害类型", _DAMAGE[ammo])
    if item["BombType"] == 2:
        yield _prop("投掷伤害", item["Ability"] / 100, "HP")
        yield _prop("伤害类型", "爆破伤害")
    if 61 in fields:
        if ammo == 4:
            # 等离子、反物质胶囊没有 AmmoDesc，取 SkillSystem 的两项外圈半径。
            radius = {1607: 8, 1608: 20}[item["ID"]]
        else:
            radius = components["AmmoDesc"]["blastRadius1"]
        yield _prop("爆炸半径", radius, "m")
    if 68 in fields:
        yield _prop("干扰单位", item["HpMax"], "个")
        yield _prop("基础干扰效果", item["Ability"], "%")
        # GetPropValue 70 使用已初始化的新游戏分支，不使用主菜单的空历史回退。
        yield _prop("基础干扰时间", item["Ability"] / 50, "秒")
    if 59 in fields:
        unit = components["UnitDesc"]
        yield _prop("飞行速度", unit["maxMovementSpeed"], "m/s")
        yield _prop("伤害类型", "能量伤害")
        weapons = (("1", "主炮"), ("0", "舰炮")) if 62 in fields else (("0", "基础"),)
        for suffix, name in weapons:
            yield _prop(name + "伤害", unit["attackDamage" + suffix] / 100, "HP")
            yield _prop(name + "射速", _shots_per_second(unit, suffix), "发/秒")
            yield _prop(name + "射程", unit["attackRange" + suffix], "m")


def _materials(item, fields, config):
    """补充燃料、增产剂、透镜等物品的未喷涂参数。"""
    if 2 in fields:
        yield _prop("燃料类型", {1: "化学", 2: "核能", 4: "质能", 8: "储存"}[item["FuelType"]])
    if 31 in fields:
        yield _prop("机甲功率提升", round(item["ReactorInc"] * 100), "%")
    if 37 in fields:
        yield _prop("潜在能量", item["Potential"], "J")
    if 54 in fields:
        yield _prop("手动制造加速", item["Ability"], "%")
    if 36 in fields:
        yield _prop("初始寿命", config["solarSailLife"], "秒")
    if item["CatalystType"] == 1:
        yield _prop("射线接收功率倍率", item["Ability"] / 100, "倍")
    if 29 in fields:
        # Cargo.incTable、accTable、powerTable 按 Ability 索引，原值为千分比。
        bonuses = {1: (125, 250, 300), 2: (200, 500, 700), 4: (250, 1000, 1500)}
        extra, speed, power = bonuses[item["Ability"]]
        yield _prop("喷涂次数", item["HpMax"], "次")
        yield _prop("额外产出", extra / 10, "%")
        yield _prop("生产加速", speed / 10, "%")
        yield _prop("额外电力消耗", power / 10, "%")


def build_equipment(game: Path, dump: Path) -> dict[int, list[dict]]:
    """按数字物品 ID 生成额外属性。提取文件混用、组件缺失或两条读取路径不一致时停止。"""
    manifest = json.loads((dump / "manifest.json").read_text(encoding="utf-8"))
    items = json.loads((dump / "items.json").read_text(encoding="utf-8"))
    facts = json.loads((dump / "power.json").read_text(encoding="utf-8"))
    source = facts["source"]
    if facts["schema"] != "factory-statistics-facts/v1":
        raise ValueError("不支持的电力数据格式")
    fingerprints = ("gameVersion", "steamBuildId", "resourcesSha256")
    if any(source[key] != manifest[key] for key in fingerprints):
        raise ValueError("电力数据与图鉴原型版本不一致")
    powers = {row["ID"]: row for row in facts["items"]}
    if not len(powers) == len(facts["items"]) == len(items) == manifest["counts"]["items"]:
        raise ValueError("物品和电力数据条数不一致或存在重复 ID")
    assets, models, config = _load_assets(game, source, items)
    result = {}
    for item in items:
        key, model_id = item["ID"], item["ModelIndex"]
        if key in result or key not in powers or powers[key]["ModelIndex"] != model_id:
            raise ValueError(f"物品 {key} 重复或与电力数据模型不符")
        fields = set(item["DescFields"])
        components = _components(assets, models[model_id]) if model_id else {}
        # 工厂脚本按固定字节布局解析，另用类型树核对同一组件的字段，防止错位或漏读。
        power, actual = powers[key]["power"], components.get("PowerDesc")
        if (power is None) != (actual is None) or (
            power is not None and any(actual[name] != value for name, value in power.items())
        ):
            raise ValueError(f"物品 {key} 的 PowerDesc 与电力数据不符")
        props = []
        if 53 in fields:
            # GetPropValue 53 读取 ModelProto.HpMax；ItemProto.HpMax 另用于弹药和喷涂次数。
            props.append(_prop("基础耐久度", models[model_id]["HpMax"] // 100, "HP"))
        props.extend(_combat(item, fields, components))
        props.extend(_power(fields, power, components))
        props.extend(_production(fields, components, config))
        props.extend(_logistics(fields, components, config))
        props.extend(_materials(item, fields, config))
        if len({prop["label"] for prop in props}) != len(props):
            raise ValueError(f"物品 {key} 存在同名属性")
        result[key] = props
    return result
