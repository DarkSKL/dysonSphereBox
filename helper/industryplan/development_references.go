package industryplan

// respectsExplicitStorage 只根据实际要求的储存端口检查显式仓储星。
// 普通单星和撤站可以略过本档不用的仓储引用，但辅助燃料或替代工艺新产生的余料不能改在别处储存。
// StoragePlanetID 只是全局摘要，未填或有多个仓储站时会为零。
func respectsExplicitStorage(req Request, book Result) bool {
	if !enabled(req.EnableStorage, true) || req.StoragePlanetID == 0 {
		return true
	}
	if book.StoragePlanetID != 0 && book.StoragePlanetID != req.StoragePlanetID {
		return false
	}
	for _, site := range book.Planets {
		if site.PlanetID == req.StoragePlanetID {
			continue
		}
		for _, port := range site.Ports {
			if port.Kind == "storage" && (significant(port.RatePerMinute) || port.StorageItems > 0) {
				return false
			}
		}
	}
	return true
}
