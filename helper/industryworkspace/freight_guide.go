package industryworkspace

// 文件职责：把已核准的逐塔份额及补给清单写成可直接查阅的 CSV。使用：ZIP 和蓝图书共用施工说明。
// 边界：不改变 ZIP 成员。表只使用原版物品名、固定文案和数值，不把存档自定义名称拼接为电子表格内容。

import (
	"encoding/csv"
	"fmt"
	"math"
	"strconv"
	"strings"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// exactFreightRate 以十进制保留份额、船时、功率等参数。物料需求和净交付单独按方向取整。
func exactFreightRate(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// freightAddress 职责：提供星球、图序、分图索引、槽位与位置。使用：两份施工表。边界：图序和槽位从一开始，建筑沿用原版蓝图零基索引。
func freightAddress(s *freightSlot) []string {
	t := s.tower
	return []string{strconv.FormatInt(t.id, 10), strconv.Itoa(t.sheet), strconv.Itoa(int(t.index)), strconv.Itoa(s.number),
		strconv.FormatFloat(t.lon, 'f', 5, 64), strconv.FormatFloat(t.lat, 'f', 5, 64)}
}

// freightItemName 职责：限制 CSV 文本字段。使用：原版物品名。边界：异常名称不允许引入控制行或表格公式。
func freightItemName(name string) string {
	name = strings.TrimSpace(name)
	if strings.ContainsAny(name, "\r\n\t") || strings.HasPrefix(name, "=") || strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "@") {
		return "物品 " + strings.Join(strings.Fields(name), " ")
	}
	return name
}

// writeFreightGuide 职责：将可行动的组网步骤、外供入口和逐塔派遣表放在正文末尾。使用：TXT 原文及离线 HTML 下载。
// 边界：比例是按合同核对的长期流量，手动配对、备货和持续观察仍由玩家完成。
func (b *Bundle) writeFreightGuide(out *strings.Builder, item func(int) string, rates guideRates) {
	m := b.freight
	if m == nil || len(m.rows) == 0 {
		return
	}
	out.WriteString("\n逐塔航线与补给\n在施工说明.html 下载表格，或复制下方同名标记间的 CSV。星球编号和图序见施工清单，图内建筑索引从 0 开始，槽位从 1 开始。按经纬度找塔，经度东正西负，纬度北正南负。\n")
	for _, msg := range m.conflicts {
		fmt.Fprintln(out, msg)
	}
	out.WriteString("先隔离旧槽并清空接收槽的旧库存和订单。每座发货塔只按整塔装船数装一次船。每行的船时为共用船位的长期占用，不能逐行向上取整。按满载整船轮流发运，原版不会强制按比例分流。每行的需求均单独向上取整，配船请看整塔装船数和实际份额，各表合计以全线或整槽数据为准。\n")
	out.WriteString("按相同发货星、收货星、货物汇总航线份额，应为 1。收货预留同时核算整条航线和每对实际发收槽。即使同星多塔分别攒满出航，各来源去程也分别向上取整船，按较高的预留量留空。\n")
	out.WriteString("同一收货槽的预留已合并所有来源，重复行只看一次。运行余量扣除去程在途，开航余量还为余料分仓留足整段缓冲时间。两列不能相加。开航前清空旧库存和订单，运行中按实际在途与本地待入库量留空，余量为零时须随到随取。\n")
	out.WriteString("启动后跨多次往返检查每座塔的到货量。若支线抢船，先核对可派库存、本地和远程订单、空船、供电、翘曲器以及收货槽的在途与空位。蓝图站组已匹配的塔对不要另加手动或天体航线。实际派遣持续偏离表中流量时，按现场条件重新规划。\n")
	if len(m.feeds) > 0 {
		out.WriteString("先按下列入口把原有翘曲器外供接到本地供给槽，保留其他带口和槽位设置。给本地配送配足运输机，先让入口塔填好内部翘曲器仓。仅对《翘曲器补给.csv》列出的派船塔，等本需槽收到至少一机货、内部翘曲器仓至少有两枚后再发船。未列出的塔无需另设船用翘曲器槽。入口及运输带由玩家接通，持续补给量已计入原外供，勿重复相加。\n")
		belt, _ := transport.BeltCapacityPerMinute(max(1, b.Request.Options.BeltLevel))
		for _, e := range b.Report.External {
			s := m.feeds[e.PlanetID]
			if e.Kind != "warpers" || s == nil {
				continue
			}
			t := s.tower
			fmt.Fprintf(out, "星球 %d　第 %d 张图 #%d 第 %d 槽（经度 %.5f°，纬度 %.5f°）　翘曲器 %s 个/分钟，至少接入 %d 条所选等级传送带。\n", t.id, t.sheet, t.index, s.number, t.lon, t.lat, industryplan.DemandText(e.RatePerMinute), int(math.Ceil(e.RatePerMinute/belt)))
		}
	}
	b.writeArrivalGuide(out, item, rates)
	m.writeStationPairs(out)
	out.WriteString("\n【逐塔航线.csv】\n")
	w := csv.NewWriter(out)
	// 目标为内存中的 strings.Builder，写入不会产生 I/O 错误。外层归档负责文件写入与关闭。
	_ = w.Write([]string{"发货星", "发货图序", "发货塔索引", "发货槽", "发货经度", "发货纬度", "收货星", "收货图序", "收货塔索引", "收货槽", "收货经度", "收货纬度",
		"物品ID", "物品名", "件每分钟", "航线份额", "整塔装船数", "分摊船时", "装载百分比", "单船件数", "去程秒", "往返秒", "发货槽容量", "收货槽容量", "可容整船数", "预留整船份额", "接收速率上限每分钟", "曲速阈值米", "翘曲器每分钟", "整槽在途预留件数", "运行余量件数", "余料缓冲分钟", "含缓冲预留件数", "开航余量件数"})
	booked := make(map[*freightSlot]float64)
	for _, r := range m.rows {
		booked[r.to] += r.share * float64(r.lane.batches)
	}
	peaks := arrivalDemand(m.rows)
	startup := arrivalOccupancy(m.rows, true)
	for _, r := range m.rows {
		l, t, f := r.lane, r.from.tower, r.share
		// 同一收货槽可能接收多座发货塔的订单，按整槽合计份额留足完整船次。
		batches := max(float64(peaks[r.to]), min(float64(r.to.batches), math.Ceil(booked[r.to])))
		reserved := int(math.Ceil(batches * l.cargo))
		launch := max(reserved, int(math.Ceil(float64(startup[r.to])*l.cargo)))
		values := append(freightAddress(r.from), freightAddress(r.to)...)
		limit := ""
		if !math.IsInf(r.to.limit, 1) {
			limit = exactFreightRate(r.to.limit)
		}
		_ = w.Write(append(values, strconv.Itoa(l.key.item), freightItemName(item(l.key.item)), rates.demand("routeItems", l.rate*f), exactFreightRate(f),
			strconv.Itoa(t.ships), exactFreightRate(l.load*f), strconv.Itoa(int(t.launch)), exactFreightRate(l.cargo), exactFreightRate(l.seconds), exactFreightRate(l.round),
			strconv.Itoa(r.from.capacity), strconv.Itoa(r.to.capacity), strconv.Itoa(r.to.batches), exactFreightRate(float64(l.batches)*f), limit, strconv.Itoa(int(t.warp)), rates.demand("routeWarpers", l.warpers*f),
			strconv.Itoa(reserved), strconv.Itoa(r.to.capacity-reserved),
			exactFreightRate(r.to.storageSeconds/60), strconv.Itoa(launch), strconv.Itoa(r.to.capacity-launch)))
	}
	w.Flush()
	out.WriteString("【逐塔航线.csv 结束】\n")
	if len(m.feeds) == 0 {
		return
	}
	out.WriteString("\n【翘曲器补给.csv】\n")
	_ = w.Write([]string{"补给星", "补给图序", "补给塔索引", "本供槽", "补给经度", "补给纬度", "派船星", "派船图序", "派船塔索引", "本需槽", "派船经度", "派船纬度", "整塔装船数", "本需槽容量", "翘曲器每分钟"})
	for _, site := range b.Report.Planets {
		feed := m.feeds[site.ID]
		if feed == nil {
			continue
		}
		for _, t := range m.towers[site.ID] {
			if t.warpers <= 0 {
				continue
			}
			s := t.slot(1210)
			values := append(freightAddress(feed), freightAddress(s)...)
			_ = w.Write(append(values, strconv.Itoa(t.ships), strconv.Itoa(s.capacity), rates.demand("warperSupply", t.warpers)))
		}
	}
	w.Flush()
	out.WriteString("【翘曲器补给.csv 结束】\n")
}
