package quant

// 文件职责：以有理数归并每条产线的物料速率。使用：构造流图并在输出时从数据集读取物品名称。边界：仅抵消同一节点内的输入与输出。

import (
	"fmt"
	"math/big"
	"sort"
)

// normalizeExactFlowRates 职责：按精确有理数校验、合并并按物品 ID 排序速率；使用：规范图构造；边界：新精确快照强制每条速率携带规范 Exact 且投影一致，纯旧快照读取有限浮点；保留任意微小正流，负值与未知物品直接失败。
func normalizeExactFlowRates(d *Dataset, input []ItemRate, label string, strictExact bool) ([]flowRateItem, error) {
	values := map[int]*big.Rat{}
	for _, rate := range input {
		item, ok := d.ByID[rate.ItemID]
		if !ok || rate.RatePerMinute < 0 || !isFiniteFloat(rate.RatePerMinute) {
			return nil, qerror("Q_E_FLOW", fmt.Sprintf("%s 的物品 %d %s 或流量 %.9g 无效", label, rate.ItemID, item.Name, rate.RatePerMinute))
		}
		var v *big.Rat
		var err error
		if strictExact {
			if rate.Exact == nil {
				return nil, qerror("Q_E_FLOW", fmt.Sprintf("%s 的物品 %d %s 缺少精确流量字段", label, rate.ItemID, item.Name))
			}
			v, err = ratFromExactWithFloat(rate.Exact, rate.RatePerMinute)
		} else {
			v, err = ratFromFloat(rate.RatePerMinute)
		}
		if err != nil || v.Sign() < 0 {
			return nil, qerror("Q_E_FLOW", fmt.Sprintf("%s 的物品 %d %s 精确流量无效", label, rate.ItemID, item.Name))
		}
		values[rate.ItemID] = ratAdd(values[rate.ItemID], v)
	}
	ids := make([]int, 0, len(values))
	for id, value := range values {
		if value.Sign() > 0 {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	out := make([]flowRateItem, 0, len(ids))
	for _, id := range ids {
		out = append(out, flowRateItem{itemID: id, rate: values[id], exact: strictExact})
	}
	return out, nil
}

// netExactFlowRates 职责：以精确有理数抵消同一产线实例内部同物品输入与输出；使用：规范图构造；边界：仅在单产线内部抵消，不吞掉不同节点间循环边。
func netExactFlowRates(inputs, outputs []flowRateItem) ([]flowRateItem, []flowRateItem) {
	inMap := map[int]flowRateItem{}
	outMap := map[int]flowRateItem{}
	for _, r := range inputs {
		inMap[r.itemID] = r
	}
	for _, r := range outputs {
		outMap[r.itemID] = r
	}
	idSet := map[int]bool{}
	for id := range inMap {
		idSet[id] = true
	}
	for id := range outMap {
		idSet[id] = true
	}
	ids := make([]int, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	resIn, resOut := []flowRateItem{}, []flowRateItem{}
	for _, id := range ids {
		inItem, hasIn := inMap[id]
		outItem, hasOut := outMap[id]
		if hasIn && hasOut {
			diff := ratSub(outItem.rate, inItem.rate)
			isExact := inItem.exact && outItem.exact
			if diff.Sign() < 0 {
				resIn = append(resIn, flowRateItem{itemID: id, rate: ratNeg(diff), exact: isExact})
			} else if diff.Sign() > 0 {
				resOut = append(resOut, flowRateItem{itemID: id, rate: diff, exact: isExact})
			}
		} else if hasIn {
			resIn = append(resIn, inItem)
		} else if hasOut {
			resOut = append(resOut, outItem)
		}
	}
	return resIn, resOut
}

// flowItemsToDTO 职责：将内部精确流量项转回 ItemRate 切片供规范键序列化；使用：BuildFlowGraphContext；边界：保留原 exact 标记。
func flowItemsToDTO(d *Dataset, items []flowRateItem) []ItemRate {
	out := make([]ItemRate, 0, len(items))
	for _, item := range items {
		dto := ItemRate{ItemID: item.itemID, Name: d.ByID[item.itemID].Name, RatePerMinute: ratFloat64(item.rate)}
		if item.exact {
			dto.Exact = exactFromRat(item.rate)
		}
		out = append(out, dto)
	}
	return out
}

// flowEndpointIDs 职责：生成稳定错误端点列表；使用：守恒诊断；边界：只返回节点键，不访问用户路径。
func flowEndpointIDs(endpoints []flowEndpoint) []string {
	out := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		out = append(out, endpoint.node)
	}
	return out
}
