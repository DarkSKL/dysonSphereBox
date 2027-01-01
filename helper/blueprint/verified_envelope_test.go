package blueprint

import (
	"errors"
	"strings"
	"testing"
)

func envelopeFixture(t testing.TB, binaryVersion int32, envelopeVersion int) string {
	t.Helper()
	doc := Document{BinaryVersion: binaryVersion, GameVersion: "0.10.35.29151", Name: "旧名+", Author: "原作者", Description: "旧,描述", Areas: []Area{{}}, Buildings: []Building{{ItemID: 2302, ModelIndex: 62, InputObjIdx: -1, OutputObjIdx: -1}}}
	encoded, err := Encode(doc, envelopeVersion)
	if err != nil {
		t.Fatal(err)
	}
	return encoded.Blueprint
}

func signEnvelopeText(signed string) string { return signed + "\"" + MD5F([]byte(signed)) }

func TestVerifiedEnvelopeMatchesEncode(t *testing.T) {
	for version := range 2 {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			original := envelopeFixture(t, int32(version), version)
			if version == 1 {
				first := strings.IndexByte(original, '"')
				fields := strings.Split(original[:first], ",")
				fields[12] = "unknown%field"
				fields[13] = "opaque+flags"
				original = signEnvelopeText(strings.Join(fields, ",") + original[first:len(original)-33])
			}
			doc, verified, err := ReadVerifiedEnvelope(" \r\n" + original + "\n")
			if err != nil {
				t.Fatal(err)
			}
			same, err := verified.Rewrite(doc.Name, doc.Description)
			if err != nil || same.Blueprint != original {
				t.Fatalf("原样重写结果不同：%v", err)
			}
			title, desc := "新, 名+%\"\n", "描述, +%\"\u2603\n"
			doc.Name, doc.Description = title, desc
			want, err := Encode(doc, doc.EnvelopeVersion)
			if err != nil {
				t.Fatal(err)
			}
			doc.EnvelopeFields[9] = "mutated"
			doc.Buildings[0].ItemID = 9999
			doc.OriginalGzip[0] ^= 0xff
			got, err := verified.Rewrite(title, desc)
			if err != nil || got != want {
				t.Fatalf("信封等价失败：%v", err)
			}
			reopened, err := Decode(got.Blueprint, true)
			if err != nil || reopened.Author != (map[int]string{0: "", 1: "原作者"})[version] || reopened.Buildings[0].ItemID != 2302 {
				t.Fatalf("可变文档影响原信封：%v", err)
			}
		})
	}
}

func TestVerifiedEnvelopeRejectsDamagedInputAndLength(t *testing.T) {
	source := envelopeFixture(t, 0, 0)
	badHash := source[:len(source)-1]
	if strings.HasSuffix(source, "0") {
		badHash += "1"
	} else {
		badHash += "0"
	}
	start := strings.IndexByte(source, '"')
	signed := source[:start+1]
	for _, tc := range []struct{ code, text string }{
		{"BP_E_HASH", badHash},
		{"BP_E_BASE64", signEnvelopeText(signed + "?bad")},
		{"BP_E_PAYLOAD", signEnvelopeText(signed + "eA==")},
	} {
		_, got, err := ReadVerifiedEnvelope(tc.text)
		var invalid *Error
		if !errors.As(err, &invalid) || invalid.Code != tc.code || got.text != "" {
			t.Fatalf("应拒绝 %s：%v", tc.code, err)
		}
	}
	if _, err := (VerifiedEnvelope{}).Rewrite("foo", "bar"); err == nil {
		t.Fatal("零值凭据不得生成")
	}
	_, env, err := ReadVerifiedEnvelope(source)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := env.Rewrite("", "")
	if err != nil {
		t.Fatal(err)
	}
	atLimit := strings.Repeat("a", MaxTextBytes-empty.Length)
	exact, err := env.Rewrite(atLimit, "")
	if err != nil || exact.Length != MaxTextBytes || len(exact.Blueprint) != MaxTextBytes {
		t.Fatal("恰好位于上限的结果应可写")
	}
	if _, err := env.Rewrite(atLimit+"a", ""); err == nil {
		t.Fatal("超长信封应拒绝")
	}
}
