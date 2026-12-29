// 文件职责：封装地图种子原生服务。
// 使用：观测台调用类型化接口。边界：只解包响应和转换桥接异常。
import * as service from '../../../wailsjs/go/seed/Service'
import {seedcontract} from '../../../wailsjs/go/models'
import type {
  ExportFile, GalaxyView, HitPage, LegacyImport, Mode, ProfileDTO, ResourceMode, RuleDraft, RuleImport,
  SaveProfileRequest, SearchGroup, SearchProgressEvent, SeedListImport, SeedMeta, SeedParams,
  StarFilterResult, StarLand, StartSearchRequest,
} from '../../types/seed'

export class SeedServiceError extends Error {
  constructor(readonly code: string, message: string, readonly suggestion?: string, readonly detail?: string) { super(message) }
}
interface Response {code: string; message: string; suggestion?: string; detail?: string; data?: unknown}
const ready = (): void => {
  if (!(window as Window & {go?: {seed?: {Service?: unknown}}}).go?.seed?.Service) {
    throw new SeedServiceError('BRIDGE_UNAVAILABLE', '请在戴森球盒子桌面应用中使用地图种子')
  }
}
async function unwrap<T>(request: () => Promise<Response>): Promise<T> {
  ready()
  const result = await request()
  if (result.code !== 'OK') throw new SeedServiceError(result.code, result.message, result.suggestion, result.detail)
  // 原生枚举使用文本 JSON，生成器把其底层整数作为声明类型，页面按实际传输契约读取。
  return result.data as T
}

// =============== 星系查看与筛选 ===============
export const getMeta = (): Promise<SeedMeta> => unwrap(service.GetMeta)
export const generateGalaxy = (seed: number, params: SeedParams, resourceMode: ResourceMode): Promise<GalaxyView> =>
  unwrap(() => service.GenerateGalaxy(new seedcontract.GalaxyRequest({seed, params, resourceMode})))
export const getStarLandPercents = (seed: number, params: SeedParams, starIndex: number): Promise<StarLand> =>
  unwrap(() => service.GetStarLandPercents(new seedcontract.StarLandRequest({seed, params, starIndex})))
export const filterGalaxy = (seed: number, params: SeedParams, ruleDraft: RuleDraft): Promise<StarFilterResult> =>
  unwrap(() => service.FilterGalaxy(new seedcontract.FilterGalaxyRequest({seed, params, ruleDraft})))

// =============== 档案与扫描生命周期 ===============
export const listProfiles = (mode: Mode): Promise<ProfileDTO[]> => unwrap(() => service.ListProfiles(mode))
export const saveProfile = (req: SaveProfileRequest): Promise<ProfileDTO> =>
  unwrap(() => service.SaveProfile(new seedcontract.SaveProfileRequest(req)))
export const deleteProfile = (id: string): Promise<void> => unwrap(() => service.DeleteProfile(id))
export const getHitsPage = (id: string, page: number): Promise<HitPage> => unwrap(() => service.GetHitsPage(id, page))
export const startSearch = (req: StartSearchRequest): Promise<SearchProgressEvent> =>
  unwrap(() => service.StartSearch(new seedcontract.StartSearchRequest(req)))
export const pauseSearch = (): Promise<SearchProgressEvent> => unwrap(service.PauseSearch)
export const cancelSearch = (): Promise<SearchProgressEvent> => unwrap(service.CancelSearch)
export const getSearchState = (): Promise<SearchProgressEvent> => unwrap(service.GetSearchState)

// =============== 系统对话框与旧档案迁移 ===============
export const importRules = (mode: Mode): Promise<RuleImport> => unwrap(() => service.ImportRuleFileDialog(mode))
export const exportRules = (mode: Mode, conditionGroups: SearchGroup[][]): Promise<ExportFile> =>
  unwrap(() => service.ExportRuleFileDialog(new seedcontract.RuleExportRequest({mode, conditionGroups})))
export const importSeedList = (): Promise<SeedListImport> => unwrap(service.ImportSeedListFileDialog)
export const exportSeedList = (profileId?: string, seedListToken?: string): Promise<ExportFile> =>
  unwrap(() => service.ExportSeedListFileDialog(new seedcontract.SeedListExportRequest({profileId, seedListToken})))
export const exportHits = (profileId: string): Promise<ExportFile> => unwrap(() => service.ExportHitsFileDialog(profileId))
export const importLegacy = (req: LegacyImport): Promise<{imported: number; skipped: number}> =>
  unwrap(() => service.ImportLegacyProfiles(new seedcontract.LegacyProfileImportRequest(req)))
