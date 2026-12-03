package stationfeed

// 文件职责：独立证明集装带件数/货包单位、实际取料臂和逐段扣账。使用：塔场签核。边界：原型承托与库存槽必须有效。
import (
	"errors"
	"math/big"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/utils/exact"
)

// TestStackAndInserterBoundaries 职责：在实际证据链上检查精确等号与最小超额。使用：货包带、臂和库存消耗。边界：旧兼容入口和有理数入口得到相同额度。
func TestStackAndInserterBoundaries(t *testing.T) {
	budget := PortBudget{ItemsPerCargo: 4}
	eps := big.NewRat(1, 1000000000000)
	packets, capacity, err := budget.BeltLoadRat(3, big.NewRat(7200, 1))
	if err != nil || packets.Cmp(big.NewRat(1800, 1)) != 0 || capacity.Cmp(packets) != 0 {
		t.Fatalf("货包上限 %v %v %v", packets, capacity, err)
	}
	if _, _, err := budget.BeltLoadRat(3, exact.Add(big.NewRat(7200, 1), eps)); !errors.Is(err, ErrCapacity) {
		t.Fatal("超出集装带上限", err)
	}
	if r, e := geometry.InserterCapacityRat(4, 2); e != nil || r.Cmp(big.NewRat(3600, 7)) != 0 {
		t.Fatal(r, e)
	}
	if r, e := geometry.BeltCapacityRat(1); e != nil || r.Cmp(big.NewRat(360, 1)) != 0 {
		t.Fatal(r, e)
	}
	tower := blueprint.Building{Index: 0, ItemID: 2103, ModelIndex: 49, OutputObjIdx: -1, InputObjIdx: -1, Parameters: make([]int32, stationWords)}
	tower.Parameters[0], tower.Parameters[3] = 1001, 100
	tower.Parameters[192], tower.Parameters[193], tower.Parameters[pilerField] = 1, 1, 4
	records := []blueprint.Building{tower, {Index: 1, ItemID: 2003, ModelIndex: 37, InputObjIdx: 0, InputFromSlot: 0, OutputObjIdx: -1}, {Index: 2, ItemID: 2014, ModelIndex: 483, InputObjIdx: 1, OutputObjIdx: 3, Parameters: []int32{2}}, {Index: 3, ItemID: 2302, RecipeID: 1, OutputObjIdx: -1, InputObjIdx: -1}}
	makeFeed := func(r *big.Rat) FeedRat {
		return FeedRat{StationIndex: 0, Port: 0, ItemID: 1001, TotalItemsPerMinute: exact.Clone(r), Taps: []TapRat{{SorterIndex: 2, MachineIndex: 3, ItemsPerMinute: exact.Clone(r)}}}
	}
	scenario := &Scenario{StationPilerLevel: 4}
	full := big.NewRat(3600, 7)
	proofs, err := VerifyDirectFeedsRat(records, scenario, []FeedRat{makeFeed(full)})
	if err != nil {
		t.Fatal(err)
	}
	if proofs[0].Belts[0].PacketsPerMinute.Cmp(big.NewRat(900, 7)) != 0 {
		t.Fatal("额定臂按货包倍率错误放大")
	}
	extra := makeFeed(exact.Add(full, eps))
	if _, err = VerifyDirectFeedsRat(records, scenario, []FeedRat{extra}); !errors.Is(err, ErrCapacity) {
		t.Fatal("臂微量超载", err)
	}
	leak := makeFeed(full)
	leak.TotalItemsPerMinute = exact.Sub(full, eps)
	if _, err = VerifyDirectFeedsRat(records, scenario, []FeedRat{leak}); !errors.Is(err, ErrFlow) {
		t.Fatal("接受了未闭合的份额", err)
	}
	legacy := Feed{StationIndex: 0, ItemID: 1001, TotalItemsPerMinute: 1, Taps: []Tap{{SorterIndex: 2, MachineIndex: 3, ItemsPerMinute: 1}}}
	out, err := VerifyDirectFeeds(records, scenario, []Feed{legacy})
	if err != nil {
		t.Fatal(err)
	}
	v, err := quant.ParseExactNumber(out[0].Belts[0].PacketsPerMinuteExact)
	if err != nil || v.Cmp(big.NewRat(1, 4)) != 0 {
		t.Fatal("兼容报告丢失货包分数", err)
	}
	legacy.TotalItemsPerMinuteExact = quant.ToExactNumber(exact.One())
	if _, err := VerifyDirectFeeds(records, scenario, []Feed{legacy}); err == nil {
		t.Fatal("部分精确输入份额被误判为旧快照")
	}

}
