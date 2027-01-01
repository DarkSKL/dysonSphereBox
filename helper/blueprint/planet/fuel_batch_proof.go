package planet

// 文件职责：复用一次规划中原位燃料单元已经通过的独立蓝图检查。使用：补电和重定航线后。
// 边界：不保存建筑对象，塔位占用、地形、燃料吞吐、实际负荷和整星编码每次照常核验。

import (
	"context"
	"sync"
)

// fuelBatchShape 覆盖 fuelBatch 的全部构造参数，原型和插口来自同一原版目录。
// 独立 Build 不读取星球数据，星号只用于报错，连续起始编号在装配时统一重排为零。
type fuelBatchShape struct {
	at                                           Position
	step                                         float64
	count, facility, model, fuel, sorter, remote int
	warpers                                      bool
}

// fuelBatchProofs 只登记本次任务的成功记录。到达上限后未见过的组合继续原样检查。
type fuelBatchProofs struct {
	mu     sync.Mutex
	passed map[fuelBatchShape]struct{}
}

// check 仅接收当前 fuelBatch 刚生成、尚未改写的机组。断链、越界或非连续编号仍交由 Build 诊断。
func (proofs *fuelBatchProofs) check(ctx context.Context, id int64, shape fuelBatchShape, layout []Object) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if proofs == nil || !isolatedFuelIndices(layout) {
		_, err := Build(ctx, Request{PlanetID: id, Objects: layout})
		return err
	}
	proofs.mu.Lock()
	_, ok := proofs.passed[shape]
	proofs.mu.Unlock()
	if ok {
		return ctx.Err()
	}
	if _, err := Build(ctx, Request{PlanetID: id, Objects: layout}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	proofs.mu.Lock()
	if len(proofs.passed) < 4096 {
		if proofs.passed == nil {
			proofs.passed = make(map[fuelBatchShape]struct{})
		}
		proofs.passed[shape] = struct{}{}
	}
	proofs.mu.Unlock()
	return nil
}

// isolatedFuelIndices 核对编号平移不改变独立蓝图连接，并防止整数回绕。
func isolatedFuelIndices(layout []Object) bool {
	if len(layout) == 0 || layout[0].Building.Index < 0 {
		return false
	}
	base := int64(layout[0].Building.Index)
	for i := range layout {
		b := &layout[i].Building
		if int64(b.Index) != base+int64(i) {
			return false
		}
		for _, link := range [...]int32{b.InputObjIdx, b.OutputObjIdx} {
			if link != -1 && (link == b.Index || int64(link) < base || int64(link) >= base+int64(len(layout))) {
				return false
			}
		}
	}
	return true
}
