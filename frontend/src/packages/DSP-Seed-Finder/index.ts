// 文件职责：暴露地图种子查找器的稳定公开接口，供仓库、组合式函数与测试统一引用。
// 使用：页面与业务层只从本文件导入；Worker 加载细节和 WASM 绑定保留在内部模块。
// 边界：不直接导出 engine.ts 或 WASM 绑定，避免算法资源进入主线程包。

export {
  DEFAULT_BATCH_SIZE,
  DEFAULT_SEED_PARAMS,
  GAS_TYPES,
  MAX_BATCH_SIZE,
  MAX_RANGE_LENGTH,
  MAX_RETAINED_HITS,
  MAX_RULE_DEPTH,
  MAX_RULE_LEAVES,
  MAX_SEED_VALUE,
  OCEAN_TYPES,
  PLANET_TYPES,
  SPECTR_TYPES,
  STAR_TYPES,
  VEIN_TYPES,
} from './src/types'
export type {
  ConditionComparison,
  ConditionDraft,
  EngineCondition,
  EngineInfo,
  EngineRule,
  GalaxyView,
  GasItemId,
  GasView,
  OceanItemId,
  PlanetType,
  PlanetView,
  RangeComparison,
  RangeSearchOptions,
  RangeSearchTask,
  RuleCombineMode,
  RuleDraft,
  RuleDraftGroup,
  RuleDraftLeaf,
  RuleDraftLeafKind,
  RuleDraftNode,
  ScalarComparison,
  SeedEngine,
  SeedEngineOptions,
  SeedFinderErrorInfo,
  SeedParams,
  SeedQueryInput,
  SeedRange,
  SearchHit,
  SearchListener,
  SearchSnapshot,
  SearchStatus,
  SpectrType,
  StarFilterResult,
  StarType,
  StarView,
  ThemeView,
  VeinSummary,
  VeinType,
  VeinView,
} from './src/types'

export {
  SEED_FINDER_ERROR_CODES,
  SeedFinderError,
  defaultErrorMessage,
  errorFromInfo,
  isSeedFinderErrorCode,
  logSeedFinderFailure,
  toSeedFinderError,
  userMessageForError,
} from './src/errors'
export type {SeedFinderErrorCode} from './src/errors'

export {
  BATCH_SIZE_VALUES,
  GAS_ITEM_IDS,
  HIVE_INITIAL_COLONIZE_VALUES,
  HIVE_MAX_DENSITY_VALUES,
  OCEAN_ITEM_IDS,
  RESOURCE_MULTIPLIER_VALUES,
  RESOURCE_VEINS,
  RANGE_COMPARISONS,
  RULE_COMBINE_MODES,
  RULE_DRAFT_LEAF_KINDS,
  SCALAR_COMPARISONS,
  STAR_COUNT_VALUES,
  THEME_IDS,
  cloneConditionDraft,
  cloneEngineRule,
  compileRuleDraft,
  computeVeinTotals,
  defaultBatchSize,
  defaultSeedParams,
  formatSeed,
  isPlainRecord,
  isSupportedEngineRule,
  parseSeedText,
  randomSeedValue,
  validateBatchSize,
  validateEngineRule,
  validateSeedParams,
  validateSeedQueryInput,
  validateSeedRange,
} from './src/rules'
export type {VeinComputationInput} from './src/rules'

export {
  createSeedEngine,
} from './src/scheduler'

export {compileSearch, priority, validateSearchRule, upgradeSearchGroup, scanBounds, searchGroupRows, MAX_SEARCH_GROUPS, MAX_SEED_LIST_LENGTH,
  type SearchPlan, type SearchGroup, type SearchRule} from './src/search-plan'
export {startPool, startRulePool, maxConcurrency} from './src/search-pool'

export {
  ENGINE_VERSION,
  PROTOCOL_VERSION,
  RULE_VERSION,
} from './src/version'

// 说明：协议校验器同时服务于构建校验测试与仓库的边界检查，不包含计算实现。
export {
  parseMainMessage,
  parseWorkerError,
  parseWorkerMessage,
  validateBatchHits,
  validateBatchRange,
  validateGalaxyView,
  validateStarFilterResult,
} from './src/protocol'
export type {
  BatchMessage,
  BatchRange,
  EndedMessage,
  EndMessage,
  ErrorMessage,
  GenerateMessage,
  GenerateResultMessage,
  InitMessage,
  MainMessage,
  NextMessage,
  ReadyMessage,
  ResultMessage,
  SearchResultMessage,
  SearchStarMessage,
  StartMessage,
  WorkerMessage,
} from './src/protocol'
