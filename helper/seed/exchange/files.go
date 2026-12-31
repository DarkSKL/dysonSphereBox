package exchange

// 文件职责：流式读取列表与原子导出文本。使用：原生对话框选定路径后调用。边界：不在内存拼接全部命中。

import (
	"DysonSphereBox/constant/seed"
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// header 职责：识别列表首列标题。使用：仅首个非空行接受。边界：不跳过后续无效行。
var header = regexp.MustCompile("(?i)^(seeds?|seed[_ ]?(code|id)|种子(号|编号)?|地图种子)$")

// parseCell 职责：读取十进制种子。使用：保留前导零含义。边界：不接受符号或小数。
func parseCell(v string) (int32, error) {
	if len(v) == 0 || len(v) > 8 {
		return 0, errors.New("种子必须是 1 至 8 位数字")
	}
	var n int32
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, errors.New("种子含有非数字字符")
		}
		n = n*10 + int32(c-'0')
	}
	return n, nil
}

// readList 职责：逐行读取第一列。使用：单个文件调用。边界：导入总字节数跨文件共享。
func readList(file string, remaining *int64, unique map[int32]struct{}) error {
	ext := strings.ToLower(filepath.Ext(file))
	if ext != ".csv" && ext != ".txt" && ext != ".tsv" {
		return errors.New("只支持 TXT、CSV 和 TSV")
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > *remaining {
		return errors.New("种子文件合计超过 10 MiB 或类型无效")
	}
	r := io.LimitedReader{R: f, N: *remaining + 1}
	sc := bufio.NewScanner(&r)
	sc.Buffer(make([]byte, 4096), seed.FileLimit+2)
	first := true
	for line := 1; sc.Scan(); line++ {
		cell := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if cell == "" {
			continue
		}
		if ext == ".csv" {
			cell, _, _ = strings.Cut(cell, ",")
		} else if ext == ".tsv" {
			cell, _, _ = strings.Cut(cell, "\t")
		}
		cell = strings.TrimSpace(cell)
		if len(cell) >= 2 && cell[0] == '"' && cell[len(cell)-1] == '"' {
			cell = strings.TrimSpace(cell[1 : len(cell)-1])
		}
		skip := first && header.MatchString(cell)
		first = false
		if skip {
			continue
		}
		n, err := parseCell(cell)
		if err != nil {
			return fmt.Errorf("%s 第 %d 行：%w", filepath.Base(file), line, err)
		}
		unique[n] = struct{}{}
		if len(unique) > seed.MaxSeedListLength {
			return errors.New("去重后超过一百万个种子")
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	*remaining = r.N - 1
	if *remaining < 0 {
		return errors.New("种子表超过 10 MiB")
	}
	return nil
}

// ReadSeeds 职责：合并去重并排序。使用：多个原生文件共用。边界：空文件返回错误。
func ReadSeeds(paths []string) ([]int32, error) {
	remaining := int64(seed.FileLimit)
	set := make(map[int32]struct{})
	for _, path := range paths {
		if err := readList(path, &remaining, set); err != nil {
			return nil, err
		}
	}
	if len(set) == 0 {
		return nil, errors.New("种子文件为空")
	}
	values := make([]int32, 0, len(set))
	for v := range set {
		values = append(values, v)
	}
	slices.Sort(values)
	return values, nil
}

// ReadRuleFile 职责：限制规则文件大小。使用：读取后交由导入器校验。边界：超限时拒绝解析。
func ReadRuleFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, seed.FileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > seed.FileLimit {
		return nil, errors.New("规则文件超过 10 MiB")
	}
	return b, nil
}

// WriteFile 职责：使用同目录临时文件写出。使用：由规则与命中导出调用。边界：失败保留目标文件并清理临时文件。
func WriteFile(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".dsbox-seed-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	w := bufio.NewWriterSize(f, 65536)
	err = write(w)
	if err == nil {
		err = w.Flush()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// WriteSeeds 职责：流式输出八位种子和回车换行。使用：回调提供有序记录。边界：不聚合命中。
func WriteSeeds(path string, stream func(func(int32) error) error) (int64, error) {
	var count int64
	err := WriteFile(path, func(w io.Writer) error {
		line := []byte("00000000\r\n")
		return stream(func(k int32) error {
			if k < 0 || k > seed.MaxSeed {
				return errors.New("待导出种子超出范围")
			}
			for i := 7; i >= 0; i-- {
				line[i] = byte(k%10) + '0'
				k /= 10
			}
			if _, err := w.Write(line); err != nil {
				return err
			}
			count++
			return nil
		})
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

// WriteRuleFile 职责：写入规则 JSON。使用：对话框确认后执行。边界：不追加历史结果。
func WriteRuleFile(path string, data []byte) error {
	return WriteFile(path, func(w io.Writer) error { _, err := io.Copy(w, bytes.NewReader(data)); return err })
}
