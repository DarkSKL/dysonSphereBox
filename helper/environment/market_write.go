package environment

// 文件职责：为市场提供机甲和球壳写入锁的调用入口。
// 使用：市场在写入、登记和回滚期间与环境页资产操作互斥；边界：调用者在锁内不再调用会自行获取资产锁的公开方法。

// WithManagedAssetWriteLock 职责：与本机机甲和球壳的写入、快照删除共用锁；使用：市场本地导入事务；边界：仅在当前进程内互斥。
func WithManagedAssetWriteLock(action func() error) error {
	assetWrites.Lock()
	defer assetWrites.Unlock()
	return action()
}
