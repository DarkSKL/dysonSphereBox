package planet

import (
	"strings"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
)

// TestOptionalMiningPowerLimitNotice 防止额外矿机退件变成已验工包的全局供电失败。
func TestOptionalMiningPowerLimitNotice(t *testing.T) {
	power := &Error{PlanetID: 301, Code: "PLANET_POWER", Message: "实装设备及充电端负荷超出供电能力"}
	for _, failure := range []error{
		power,
		&industryplan.PowerLoadError{RequiredMW: 120, Err: power},
		&blueprint.Error{Code: "GEN_E_POWER_COVERAGE", Message: "可选矿区超出电塔覆盖"},
	} {
		got := optionalMiningLimitNotice(2, failure)
		if strings.Contains(got, "POWER") || !strings.Contains(got, "2 台固体矿机") || !strings.Contains(got, "未纳入施工清单") {
			t.Fatalf("已验工地的扩采退件说明不符：%q", got)
		}
	}
	if got := optionalMiningLimitNotice(0, power); strings.Contains(got, "POWER") || !strings.Contains(got, "额外矿机未通过供电核验") {
		t.Fatalf("保留必需工地时的提示不符：%q", got)
	}
	if !strings.Contains(power.Error(), "PLANET_POWER") {
		t.Fatal("真正施工失败的原始错误变了")
	}
}
