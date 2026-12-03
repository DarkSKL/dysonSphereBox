package build

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/quant"
)

func fingerprintTestGeometry(t *testing.T, document blueprint.Document) GeometrySnapshot {
	t.Helper()
	data := &finalizedGeometry{
		proofIdentity: new(ruleProofIdentity),
		document:      newFinalizationCloner().blueprintDocument(document),
		dataset:       &quant.Dataset{},
		evidence:      &finalizationEvidence{},
	}
	var err error
	data.fingerprint, err = finalGeometryFingerprint(data.document, data.request, data.rules)
	if err != nil {
		t.Fatal(err)
	}
	data.ruleRemainder, err = ruleRemainderFingerprint(data.document, data.request, data.rules)
	if err != nil {
		t.Fatal(err)
	}
	return GeometrySnapshot{data: data}
}

func requireFingerprintError(t *testing.T, err error, code string) {
	t.Helper()
	var failure *blueprint.Error
	if !errors.As(err, &failure) || failure.Code != code {
		t.Fatalf("需要 %s，得到 %v", code, err)
	}
}

func TestRuleFingerprintPublicChecksRetainInvalidation(t *testing.T) {
	doc := blueprint.Document{Buildings: []blueprint.Building{{ItemID: 2001, InputObjIdx: -1, OutputObjIdx: -1}}}
	g := fingerprintTestGeometry(t, doc)
	proof, err := CheckRule(t.Context(), g, RuleReferences)
	if err != nil || proof.Kind() != RuleReferences {
		t.Fatalf("合法引用未签发：%v", err)
	}
	oldSHA := g.Fingerprint()
	copy := g.Document()
	copy.Buildings[0].OutputObjIdx = 99
	other := fingerprintTestGeometry(t, doc)
	if other.Fingerprint() != oldSHA {
		t.Fatal("同内容的公开摘要应相同")
	}
	_, err = CheckRule(t.Context(), other, RuleLatitude, proof)
	requireFingerprintError(t, err, "GEN_E_RULE_PROOF")

	g.data.document.Buildings[0].OutputObjIdx = 99
	proof, err = CheckRule(t.Context(), g, RuleReferences)
	requireFingerprintError(t, err, "GEN_E_FINAL_SNAPSHOT")
	if proof.data != nil {
		t.Fatal("变化的冻结快照不能得到证明")
	}
	_, err = CheckRule(t.Context(), fingerprintTestGeometry(t, copy), RuleReferences)
	requireFingerprintError(t, err, "GEN_E_SURFACE_ROUTING")
}

func TestRuleFingerprintPrivateComparisonMatchesCanonical(t *testing.T) {
	g := fingerprintTestGeometry(t, blueprint.Document{
		Name: "原名",
		Buildings: []blueprint.Building{
			{Index: 0, ItemID: 2001, Parameters: []int32{4}},
			{Index: 1, ItemID: 2001},
		},
	})
	check := func(t *testing.T, modify func(*ruleEnvironment)) {
		t.Helper()
		e := newRuleEnvironment(t.Context(), g, RuleReferences, nil)
		modify(e)
		actual := e.checkUnchanged()
		full, err := finalGeometryFingerprint(e.document, e.request, g.data.rules)
		if (actual == nil) != (err == nil && full == g.Fingerprint()) {
			t.Fatalf("私有快路径与完整规范摘要不一致，得到 %v，原摘要错误 %v", actual, err)
		}
	}
	for _, tc := range []struct {
		name   string
		modify func(*ruleEnvironment)
	}{
		{"unchanged", func(*ruleEnvironment) {}},
		{"signed zero", func(e *ruleEnvironment) { e.document.Buildings[0].LocalOffset.X = math.Float32frombits(1 << 31) }},
		{"nonfinite angle", func(e *ruleEnvironment) { e.document.Buildings[0].Yaw = float32(math.NaN()) }},
		{"parameters", func(e *ruleEnvironment) { e.document.Buildings[0].Parameters[0]++ }},
		{"nil versus empty", func(e *ruleEnvironment) { e.document.Buildings[1].Parameters = []int32{} }},
		{"omitted empty tail", func(e *ruleEnvironment) { e.document.Buildings[1].RawTail = []byte{} }},
		{"reordered", func(e *ruleEnvironment) {
			e.document.Buildings[0], e.document.Buildings[1] = e.document.Buildings[1], e.document.Buildings[0]
		}},
		{"metadata", func(e *ruleEnvironment) { e.document.Name = "改名" }},
		{"request", func(e *ruleEnvironment) { e.request.Setting.BeltLv++ }},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, tc.modify) })
	}
}

func TestRuleFingerprintBuildingFieldCoverage(t *testing.T) {
	var original blueprint.Building
	typ := reflect.TypeOf(original)
	for i := range typ.NumField() {
		field := typ.Field(i)
		t.Run(field.Name, func(t *testing.T) {
			assertDifferent := func(changed blueprint.Building) {
				t.Helper()
				if sameRuleBuilding(&original, &changed) {
					t.Fatal("新增或改变的建筑字段未进入精确比较")
				}
			}
			var changed blueprint.Building
			value := reflect.ValueOf(&changed).Elem().Field(i)
			switch value.Kind() {
			case reflect.Int32, reflect.Int16, reflect.Int8:
				value.SetInt(1)
			case reflect.Float32:
				value.SetFloat(1)
			case reflect.String:
				value.SetString("改动")
			case reflect.Slice:
				value.Set(reflect.MakeSlice(field.Type, 1, 1))
			case reflect.Struct:
				for j := range value.NumField() {
					component := value.Field(j)
					component.SetFloat(1)
					assertDifferent(changed)
					component.SetFloat(0)
				}
				return
			default:
				t.Fatalf("尚未测试字段形态 %v", value.Kind())
			}
			assertDifferent(changed)
		})
	}
}
