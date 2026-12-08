package blueprint

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"io"
	"os"
	"strings"
	"testing"
)

// TestCompressedPayloadOwnsBytes 验证并发编码和旧图回读顺序下，已发布负载仍与同版本默认 gzip 逐字相等。
func TestCompressedPayloadOwnsBytes(t *testing.T) {
	type sample struct{ packed, expected []byte }
	samples := make(chan sample, 12)
	for n := 1; n <= cap(samples); n++ {
		go func() {
			raw := bytes.Repeat([]byte{byte(n), 7, 9}, 300*n)
			var reference bytes.Buffer
			gz := gzip.NewWriter(&reference)
			_, _ = gz.Write(raw)
			_ = gz.Close()
			got, err := compressPayload(raw)
			if err != nil {
				t.Errorf("压缩负载：%v", err)
			}
			samples <- sample{got, reference.Bytes()}
		}()
	}
	var saved []sample
	for range cap(samples) {
		saved = append(saved, <-samples)
	}
	for _, row := range saved {
		if !bytes.Equal(row.packed, row.expected) {
			t.Fatal("复用工作内存后，已返回的 gzip 字节发生变化")
		}
	}
}

// TestEncodingChecksWholeGzip 核对流式对照会读到 CRC，并按完整原文判断拼接成员、长度与中途差异。
func TestEncodingChecksWholeGzip(t *testing.T) {
	first := bytes.Repeat([]byte("矿区与制造"), 8000)
	second := []byte("末尾")
	a, err := compressPayload(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := compressPayload(second)
	if err != nil {
		t.Fatal(err)
	}
	joined := bytes.Join([][]byte{a, b}, nil)
	raw := bytes.Join([][]byte{first, second}, nil)
	if got, err := unzip(joined, raw); err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("完整的拼接成员不能复读：%v", err)
	}
	corrupt := bytes.Clone(joined)
	corrupt[len(corrupt)-8] ^= 1
	different := bytes.Clone(raw)
	different[len(different)/2] ^= 1
	for _, sample := range []struct{ packed, raw []byte }{
		{corrupt, raw}, {joined[:len(joined)-1], raw}, {joined, raw[:len(raw)-1]}, {joined, append(bytes.Clone(raw), 0)}, {joined, different},
	} {
		if _, err := unzip(sample.packed, sample.raw); err == nil {
			t.Fatal("接受了损坏的尾部或不同的原文")
		}
	}
}

// BenchmarkColdRealSheet 取整书中最大的一张施工图，比较不复用原压缩负载时的编码。
func BenchmarkColdRealSheet(b *testing.B) {
	fixture := os.Getenv("DSBOX_CODEC_ZIP")
	if fixture == "" {
		b.Skip("ZIP fixture not selected")
	}
	z, e := zip.OpenReader(fixture)
	if e != nil {
		b.Fatal(e)
	}
	defer z.Close()
	var file *zip.File
	for _, f := range z.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".txt") && strings.Contains(f.Name, "/") && (file == nil || f.UncompressedSize64 > file.UncompressedSize64) {
			file = f
		}
	}
	if file == nil {
		b.Fatal("归档中未找到施工图")
	}
	r, e := file.Open()
	if e != nil {
		b.Fatal(e)
	}
	p, e := io.ReadAll(r)
	r.Close()
	if e != nil {
		b.Fatal(e)
	}
	d, e := Decode(strings.TrimSpace(strings.TrimPrefix(string(p), "\uFEFF")), true)
	if e != nil {
		b.Fatal(e)
	}
	d.OriginalGzip = nil
	raw, e := encodeBinary(d)
	if e != nil {
		b.Fatal(e)
	}
	enc, e := Encode(d, d.EnvelopeVersion)
	if e != nil {
		b.Fatal(e)
	}
	if !enc.Verified {
		b.Fatal("编码结果未通过严格自检")
	}
	b.Logf("fixture %s buildings=%d raw=%x encoded=%x", file.Name, len(d.Buildings), sha256.Sum256(raw), sha256.Sum256([]byte(enc.Blueprint)))
	b.Run("binary", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, e := encodeBinary(d); e != nil {
				b.Fatal(e)
			}
		}
	})
	b.Run("strict", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, e := Encode(d, d.EnvelopeVersion); e != nil {
				b.Fatal(e)
			}
		}
	})
}
