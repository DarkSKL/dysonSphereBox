package store

// 文件职责：紧凑保存有序种子表。使用：仅后端按需读取。边界：拒绝损坏的长度和无效排序。

import (
	"DysonSphereBox/constant/seed"
	model "DysonSphereBox/model/seed"
	"encoding/binary"
	"errors"
)

// EncodeSeeds 职责：输出小端序整数序列。使用：写入种子表前调用。边界：空切片表示区间模式。
func EncodeSeeds(values []int32) ([]byte, error) {
	if len(values) > seed.MaxSeedListLength {
		return nil, errors.New("种子表超过一百万条")
	}
	b := make([]byte, len(values)*4)
	for i, k := range values {
		if k < 0 || k > seed.MaxSeed || i > 0 && values[i-1] >= k {
			return nil, errors.New("种子表需严格升序且不重复")
		}
		binary.LittleEndian.PutUint32(b[i*4:], uint32(k))
	}
	return b, nil
}

// DecodeSeeds 职责：校验并解码种子表。使用：续扫或导出时读取。边界：损坏的数据不得用于恢复游标。
func DecodeSeeds(b []byte, count int) ([]int32, error) {
	if count <= 0 || count > seed.MaxSeedListLength || len(b) != count*4 {
		return nil, errors.New("本地种子表长度异常")
	}
	values := make([]int32, count)
	for i := range values {
		k := int32(binary.LittleEndian.Uint32(b[i*4:]))
		if k < 0 || k > seed.MaxSeed || i > 0 && values[i-1] >= k {
			return nil, errors.New("本地种子表内容异常")
		}
		values[i] = k
	}
	return values, nil
}

// GetSeeds 职责：获取完整列表。使用：仅在需要数据的工作流调用。边界：不会通过档案查询发送到页面。
func GetSeeds(id string) ([]int32, error) {
	db, err := database()
	if err != nil {
		return nil, err
	}
	var row model.SeedList
	if err = db.Where("profile_id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	return DecodeSeeds(row.SeedsBlob, row.Count)
}
