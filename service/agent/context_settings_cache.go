package agent

// 文件职责：按真实身份读取设置，刷新已挂载的能力目录。
// 使用：设置页、插件设置依赖和首轮目录准备。边界：不替匿名身份读库，不把故障写成新配置。

import (
	engine "DysonSphereBox/agent/plugins/contextengine"
	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"encoding/json"
	"errors"
	"maps"
)

// errSettingsInvalid 职责：区分不兼容和未配置；使用：冷读；边界：保留原记录。
var errSettingsInvalid = errors.New("SETTINGS_INVALID")

// errPluginUnavailable 职责：区分插件发布失败；使用：热刷新；边界：不伪报开关有效。
var errPluginUnavailable = errors.New("PLUGIN_UNAVAILABLE")

// storedContextSettings 职责：处理首次空记录和实际读错；使用：仅从已绑定租户读取；边界：未知版本和非法配置拒绝覆盖。
func storedContextSettings(db store.ContextStore) (contextConfig, error) {
	var c contextConfig
	c.defaults()
	row, err := db.Get("settings", "config")
	if errors.Is(err, store.Unavailable) {
		return c, nil
	}
	if err != nil {
		return contextConfig{}, err
	}
	var loaded contextConfig
	if row.SchemaVersion != 1 || row.Revision == 0 || json.Unmarshal([]byte(row.Body), &loaded) != nil || loaded.Flags == nil || loaded.Daily < 0 || loaded.Daily > 1000000 {
		return contextConfig{}, errSettingsInvalid
	}
	if json.Unmarshal([]byte(row.Body), &c) != nil || c.Flags == nil {
		return contextConfig{}, errSettingsInvalid
	}
	c.Revision = row.Revision
	return c, nil
}

// contextConfigFor 职责：按本地认证快照串行冷读；使用：前台设置和插件依赖；边界：身份变化丢弃晚到结果，同账号初始读取共用快照。
func (s *AgentService) contextConfigFor(owner string) (contextConfig, error) {
	who := currentSettingsIdentity()
	if owner == "" || owner != who.owner {
		return contextConfig{}, store.Unavailable
	}
	s.alignSettings(who)
	a := &s.contextHost
	a.load.Lock()
	defer a.load.Unlock()
	a.mu.Lock()
	if a.identity != who {
		a.mu.Unlock()
		return contextConfig{}, store.Conflict
	}
	if a.initialized && a.owner == owner {
		c := a.config
		c.Flags = maps.Clone(c.Flags)
		a.mu.Unlock()
		return c, nil
	}
	epoch := a.epoch.Load()
	a.mu.Unlock()
	var c contextConfig
	if who.mode == "local" {
		c.defaults()
	} else {
		if core.GLOBAL.DB == nil {
			return contextConfig{}, store.Unavailable
		}
		ctx, cancel := store.ContextTimeout()
		defer cancel()
		db, err := s.contextStore(ctx)
		if err != nil {
			return contextConfig{}, err
		}
		if db.Owner != owner {
			return contextConfig{}, store.Conflict
		}
		c, err = storedContextSettings(db)
		if err != nil {
			return contextConfig{}, err
		}
	}
	if currentSettingsIdentity() != who {
		return contextConfig{}, store.Conflict
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.identity != who || a.epoch.Load() != epoch || a.initialized && a.config.Revision > c.Revision {
		return contextConfig{}, store.Conflict
	}
	a.owner, a.initialized, a.config = owner, true, c
	c.Flags = maps.Clone(c.Flags)
	return c, nil
}

// syncSettings 职责：补发挂载期间未就绪的二级开关；使用：身份核实或设置改变后；边界：目录刷新不持设置锁，失败关闭增强。
func (s *AgentService) syncSettings(who settingsIdentity, c contextConfig) error {
	a := &s.contextHost
	a.publish.Lock()
	defer a.publish.Unlock()
	a.mu.Lock()
	if a.identity != who || !a.initialized || a.config.Revision != c.Revision {
		a.mu.Unlock()
		return store.Conflict
	}
	key := a.stamp + "." + c.version()
	refresh := a.refresh
	if refresh == nil || a.published == key {
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()
	if currentSettingsIdentity() != who {
		return store.Conflict
	}
	if err := refresh(); err != nil {
		if k := s.kernel.Load(); k != nil {
			_ = k.rt.SetPluginEnabled(engine.ID, false)
		}
		return errPluginUnavailable
	}
	if currentSettingsIdentity() != who {
		return store.Conflict
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.identity != who || a.config.Revision != c.Revision || a.refresh == nil {
		return store.Conflict
	}
	a.published = key
	return nil
}
