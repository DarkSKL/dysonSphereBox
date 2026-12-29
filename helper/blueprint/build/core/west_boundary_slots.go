package build

// 文件职责：在真实的原料路线和交付组之间共享一份厂界分配。
// 使用：预估带头方向后将联合地面槽位写入本候选。边界：同组成员只占一个口，无法落地时保持三层规划及原有硬校验。

import (
	"DysonSphereBox/helper/blueprint/build/planning/conveyor"
	"context"
)

// matchWestGroundBoundary 职责：将实际需求投影至整数行，再按原始路线和交付组恢复位置。
// 使用：创建外接带前。边界：缺失生产端、容量不够或反向间隔冲突时不登记任何位置。
// 逻辑流：1. 原料按真实入口顺序登记 => 2. 接上每个交付组的全部来源 => 3. 一次求解后按原身份提交。
func (b *builder) matchWestGroundBoundary(ctx context.Context, groups []*mode1DeliveryGroup, inputs int, plan *denseBoundaryLayout, bottom, top, pitch float64) ([]vector, error) {
	if inputs+len(groups) > int((top-bottom)/pitch)+1 {
		return nil, nil
	}
	requests := make([]conveyor.BoundaryRequest, 0, inputs+len(groups))
	outputs := make(map[*transportRoute]conveyor.Port, len(groups))
	for _, link := range b.conveyorConnections(b.transportRoutes, true) {
		if link.route.from == nil {
			if link.target.head == nil {
				return nil, nil
			}
			requests = append(requests, conveyor.BoundaryRequest{Heads: []conveyor.Port{link.target.port()}})
		} else if link.source.head != nil {
			outputs[link.route] = link.source.port()
		}
	}
	if len(requests) != inputs {
		return nil, nil
	}
	for _, group := range groups {
		request := conveyor.BoundaryRequest{Output: true, Heads: make([]conveyor.Port, 0, len(group.members))}
		for _, route := range group.members {
			head, ok := outputs[route]
			if !ok {
				return nil, nil
			}
			request.Heads = append(request.Heads, head)
		}
		requests = append(requests, request)
	}
	slots, err := conveyor.BoundaryRows(ctx, requests, int(bottom), int(top), int(pitch), denseRouteNodeClearance/planarGridLength)
	if err != nil || slots == nil {
		return nil, err
	}
	result := make([]vector, inputs)
	for i, row := range slots {
		point := vector{x: plan.minimumX, y: float64(row)}
		if i < inputs {
			result[i] = point
		} else {
			plan.outputs[groups[i-inputs].members[0]] = point
		}
	}
	return result, nil
}
