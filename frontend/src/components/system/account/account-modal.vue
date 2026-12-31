<script setup lang="ts">
import {ArrowRight, Camera, Clock3, Eye, EyeOff, KeyRound, LockKeyhole, LogOut, Mail, PencilLine, Phone, RefreshCw, ShieldCheck, UserRound, X} from '@lucide/vue'
import {computed, nextTick, onBeforeUnmount, reactive, ref, watch} from 'vue'
import {useMessage} from 'naive-ui'
import AvatarCropperModal from '../../common/avatar-cropper-modal.vue'
import DefaultAvatarPicker from '../../common/default-avatar-picker.vue'
import {createAccountCircuit, type CircuitTrace} from './account-circuit'
import ModerationGuidanceCard from '../../common/moderation-guidance-card.vue'
import {usePreloadedAvatar} from '../../../composables/usePreloadedAvatar'
import {
  AccountApiError,
  accountAutoLoginInProgress,
  accountAvatarReview,
  accountAvatarUploading,
  accountIsAuthenticated,
  accountIsSyncing,
  accountLastError,
  accountModalRequestCount,
  accountNeedsPasswordChange,
  accountSessionKey,
  accountSessionReady,
  accountSessionStatus,
  accountUser,
  accountVerifiedEmail,
  bindAccountEmail,
  bootstrapAccountSession,
  changeAccountPassword,
  consumeAccountModalTarget,
  fetchAccountAvatarReviewPreview,
  fetchCaptcha,
  fetchDefaultAvatars,
  loginAccount,
  logoutAccount,
  normalizeAccountEmail,
  refreshAccountAvatarReview,
  refreshAccountSession,
  registerAccount,
  resetAccountPassword,
  resolveAvatarUrl,
  sendBindEmailCode,
  sendEmailCode,
  updateSelfInfo,
  uploadAccountAvatar,
  type CaptchaInfo,
  type DefaultAvatarItem,
} from '../../../services/system/account'
import {loadServerAddress, serverAddressReady, serverEffectiveAddress} from '../../../services/system/server'
import {useCropImagePicker} from '../../../composables/useCropImagePicker'
import {parseModerationFeedback, type ModerationFeedback} from '../../../utils/moderation-feedback'

interface AccountModalProps {
  readonly open: boolean
}

type AccountModalMode = 'login' | 'register' | 'resetPassword' | 'changePassword' | 'editProfile' | 'bindEmail'
type EmailCooldownScope = 'register' | 'reset' | 'bindEmail'

const props = defineProps<AccountModalProps>()
const emit = defineEmits<{close: []}>()
const message = useMessage()
const mode = ref<AccountModalMode>('login')
const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const newPassword = ref('')
const emailInput = ref('')
const emailCode = ref('')
const emailCodeSentHint = ref('')
const emailPrefilledFromLegacy = ref(false)
const captchaValue = ref('')
const captchaInfo = ref<CaptchaInfo | null>(null)
const isSubmitting = ref(false)
const isRefreshingCaptcha = ref(false)
const showPassword = ref(false)
const firstField = ref<HTMLInputElement | null>(null)
const modalCard = ref<HTMLElement | null>(null)
let previousFocus: HTMLElement | null = null
const bindEmailReturnMode = ref<'login' | 'editProfile'>('login')
const pendingBindEmailTarget = ref(false)
// 代次限制响应更新当前视图，在途锁保留到对应请求完成。
let emailCodeRequestSeq = 0
let captchaRequestSeq = 0
let submitRequestSeq = 0
let signingOutAfterPasswordChange = false
let serverRevision = 0
let disposed = false

const isAuthenticated = accountIsAuthenticated
const user = accountUser
const verifiedEmail = accountVerifiedEmail
// 历史未验证资料邮箱：仅作为首次绑定邮箱时的输入提示，不可用于找回密码或充当已绑定状态。
const legacyUnverifiedEmail = computed(() => {
  if (verifiedEmail.value) return ''
  return user.value?.email?.trim() ?? ''
})
// 已登录时登录/注册/重置视图均回落为账号概览；改密、编辑资料与首次绑定邮箱是从账号信息进入的子视图。
const isShowingProfile = computed(() => (
  isAuthenticated.value && (mode.value === 'login' || mode.value === 'register' || mode.value === 'resetPassword')
))
// 匿名注册和重置密码的发码阶段始终强制图形验证码（忽略 openCaptcha）；登录仍按 openCaptcha 开关控制。
const requiresCaptcha = computed(() => (
  !isAuthenticated.value && (
    mode.value === 'register'
    || mode.value === 'resetPassword'
    || (mode.value === 'login' && (!captchaInfo.value || captchaInfo.value.openCaptcha))
  )
))
const isRegisterLayout = computed(() => !isShowingProfile.value && mode.value === 'register')
const isDenseAuthForm = computed(() => !isShowingProfile.value && (mode.value === 'register' || mode.value === 'resetPassword'))
const formTransitionName = computed(() => mode.value === 'login' ? 'account-form-backward' : 'account-form-forward')
const viewTransitionName = computed(() => mode.value === 'editProfile' ? 'account-edit-open' : 'account-edit-return')
const titleId = computed(() => (
  isShowingProfile.value
    ? 'account-profile-title'
    : mode.value === 'login'
      ? 'account-login-title'
      : mode.value === 'register'
        ? 'account-register-title'
        : mode.value === 'resetPassword'
          ? 'account-reset-title'
          : mode.value === 'bindEmail'
            ? 'account-bind-email-title'
            : mode.value === 'changePassword'
              ? 'account-password-title'
              : 'account-edit-title'
))
const displayName = computed(() => user.value?.nickName || user.value?.userName || '')
// 自愿改密可返回账号信息；登录后被要求强制改密时不提供返回入口
const canLeavePasswordChange = computed(() => isAuthenticated.value && !accountNeedsPasswordChange.value)
// 改密校验“不含用户名”时优先使用当前用户的真实登录名；缺失时仅在输入不含 @ 时回退登录框文本，避免邮箱参与用户名校验。
const passwordAccountName = computed(() => {
  const currentUserName = user.value?.userName?.trim()
  if (currentUserName) return currentUserName
  const loginInput = username.value.trim()
  return loginInput.includes('@') ? '' : loginInput
})
// 登录模式单框自动识别：去空白输入包含 @ 时切换为邮箱图标与邮箱校验语义，注册模式保持用户名语义。
const isLoginEmailInput = computed(() => mode.value === 'login' && username.value.trim().includes('@'))

// =============== 邮箱发码倒计时与敏感草稿清理 ===============
// 说明：在途锁和冷却以服务器、用途、归一化邮箱和绑定会话隔离。换邮箱时保留原请求的锁。
const cooldownDeadlines = reactive<Record<string, number>>({})
const inFlightEmailCodes = reactive(new Set<string>())
const cooldownNow = ref(Date.now())
let cooldownTimer: ReturnType<typeof setInterval> | null = null

const pruneExpiredCooldowns = (now: number): boolean => {
  let hasActive = false
  for (const key of Object.keys(cooldownDeadlines)) {
    if (cooldownDeadlines[key] <= now) {
      delete cooldownDeadlines[key]
    } else {
      hasActive = true
    }
  }
  return hasActive
}

const stopCooldownTimer = (): void => {
  if (cooldownTimer !== null) {
    clearInterval(cooldownTimer)
    cooldownTimer = null
  }
}

const syncCooldownTimer = (): void => {
  const now = Date.now()
  cooldownNow.value = now
  if (!pruneExpiredCooldowns(now)) {
    stopCooldownTimer()
    return
  }
  if (cooldownTimer === null) {
    cooldownTimer = setInterval(() => {
      const current = Date.now()
      cooldownNow.value = current
      if (!pruneExpiredCooldowns(current)) {
        stopCooldownTimer()
      }
    }, 500)
  }
}

const startEmailCooldown = (key: string, seconds: number): void => {
  const deadline = Date.now() + Math.max(1, Math.ceil(seconds)) * 1000
  cooldownDeadlines[key] = Math.max(cooldownDeadlines[key] ?? 0, deadline)
  syncCooldownTimer()
}

const activeEmailCooldownScope = computed<EmailCooldownScope | null>(() => {
  if (mode.value === 'register') return 'register'
  if (mode.value === 'resetPassword') return 'reset'
  if (mode.value === 'bindEmail') return 'bindEmail'
  return null
})

const normalizedEmailInput = computed(() => normalizeAccountEmail(emailInput.value))
const activeEmailKey = computed(() => {
  const scope = activeEmailCooldownScope.value
  const email = normalizedEmailInput.value
  if (!scope || !email) return ''
  const bindingSession = scope === 'bindEmail' ? accountSessionKey.value : ''
  if (scope === 'bindEmail' ? !bindingSession : isAuthenticated.value) return ''
  return JSON.stringify([serverEffectiveAddress.value, scope, email, bindingSession])
})
const isSendingEmailCode = computed(() => inFlightEmailCodes.has(activeEmailKey.value))

const activeEmailCooldownSeconds = computed(() => {
  const deadline = cooldownDeadlines[activeEmailKey.value] ?? 0
  return Math.max(0, Math.ceil((deadline - cooldownNow.value) / 1000))
})

const formatDurationText = (seconds: number): string => {
  const safe = Math.max(1, Math.round(seconds))
  return safe % 60 === 0 ? `${safe / 60} 分钟` : `${safe} 秒`
}

// 换邮箱时清除旧验证码和提示，原请求仍可为有效服务器及会话记录冷却。
watch(normalizedEmailInput, (next, prev) => {
  if (next === prev || !activeEmailCooldownScope.value) return
  emailCodeRequestSeq += 1
  emailCode.value = ''
  emailCodeSentHint.value = ''
  if (emailPrefilledFromLegacy.value && next !== normalizeAccountEmail(legacyUnverifiedEmail.value)) {
    emailPrefilledFromLegacy.value = false
  }
})

// 清理临时敏感输入与旧发码提示，保留本次提交的收尾回调。
const clearSensitiveInputs = (): void => {
  emailCodeRequestSeq += 1
  showPassword.value = false
  password.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  emailCode.value = ''
  emailCodeSentHint.value = ''
  captchaValue.value = ''
}

// 关闭、切服或意外失去账号时作废提交；本人提交造成的资料更新仅清理敏感草稿。
const invalidateSubmission = (): void => { submitRequestSeq += 1 }

const captchaScope = computed(() => {
  if (!props.open || !accountSessionReady.value || isAuthenticated.value) return ''
  if (mode.value !== 'login' && mode.value !== 'register' && mode.value !== 'resetPassword') return ''
  return JSON.stringify([serverEffectiveAddress.value, mode.value])
})
watch(captchaScope, scope => {
  captchaRequestSeq += 1
  captchaInfo.value = null
  captchaValue.value = ''
  isRefreshingCaptcha.value = false
  if (scope) void refreshCaptcha()
}, {immediate: true})

watch(serverEffectiveAddress, () => {
  serverRevision += 1
  defaultAvatarsRequestSeq += 1
  isLoadingDefaultAvatars.value = false
  avatarPickerResetKey.value += 1
  defaultAvatars.value = []
  registerAvatarUrl.value = ''
  invalidateSubmission()
  clearSensitiveInputs()
}, {flush: 'sync'})

// =============== 官方默认头像拉取与草稿状态 ===============
// 说明：进入注册模式或编辑资料模式（及切换服务器）时静默拉取官方默认头像；
//       注册模式自动随机预选 1 张，编辑资料模式仅更新本地预览草稿，点击“保存资料”时随资料一并提交。
// 边界：旧版服务器或网络异常时静默置空并隐藏选盘，不弹错误提示，不阻断注册与资料编辑。
const normalizeAvatarPath = (raw?: string): string => (raw ?? '').trim().replace(/^\/+/, '')
const isSameAvatarPath = (left?: string, right?: string): boolean => {
  const a = normalizeAvatarPath(left)
  const b = normalizeAvatarPath(right)
  return Boolean(a && b && a === b)
}

const defaultAvatars = ref<DefaultAvatarItem[]>([])
const isLoadingDefaultAvatars = ref(false)
const avatarPickerResetKey = ref(0)
const registerAvatarUrl = ref('')
const profileAvatarDraft = ref('')
let defaultAvatarsRequestSeq = 0

const hasUnsavedAvatarDraft = computed(() => (
  mode.value === 'editProfile'
  && Boolean(profileAvatarDraft.value.trim())
  && !isSameAvatarPath(profileAvatarDraft.value, user.value?.headerImg)
))

// 编辑资料态当前预览命中的官方默认头像条目，用于顶部大头像右侧展示角色名。
const selectedEditDefaultAvatar = computed<DefaultAvatarItem | null>(() => (
  defaultAvatars.value.find((item) => isSameAvatarPath(item.url, profileAvatarDraft.value)) ?? null
))

const defaultAvatarScope = computed(() => {
  if (!props.open || !accountSessionReady.value) return ''
  const inRegister = !isAuthenticated.value && mode.value === 'register'
  const inEditProfile = isAuthenticated.value && mode.value === 'editProfile'
  if (!inRegister && !inEditProfile) return ''
  return JSON.stringify([serverEffectiveAddress.value, inRegister ? 'register' : 'editProfile'])
})

async function loadDefaultAvatars(): Promise<void> {
  const scope = defaultAvatarScope.value
  if (!scope) return
  const revision = serverRevision
  const reqSeq = ++defaultAvatarsRequestSeq
  if (defaultAvatars.value.length === 0) {
    isLoadingDefaultAvatars.value = true
  }
  try {
    const items = await fetchDefaultAvatars()
    if (disposed || reqSeq !== defaultAvatarsRequestSeq || revision !== serverRevision || scope !== defaultAvatarScope.value) return
    const validItems = items.filter((item) => Boolean(item?.id?.trim() && item?.url?.trim()))
    defaultAvatars.value = validItems
    if (!isAuthenticated.value && mode.value === 'register') {
      if (validItems.length === 0) {
        registerAvatarUrl.value = ''
      } else if (!validItems.some((item) => isSameAvatarPath(item.url, registerAvatarUrl.value))) {
        const picked = validItems[Math.floor(Math.random() * validItems.length)]
        if (picked) registerAvatarUrl.value = picked.url
      }
    }
  } catch {
    if (disposed || reqSeq !== defaultAvatarsRequestSeq || revision !== serverRevision) return
    defaultAvatars.value = []
    if (!isAuthenticated.value && mode.value === 'register') {
      registerAvatarUrl.value = ''
    }
  } finally {
    if (!disposed && reqSeq === defaultAvatarsRequestSeq && revision === serverRevision) {
      isLoadingDefaultAvatars.value = false
    }
  }
}

watch(defaultAvatarScope, (scope) => {
  if (scope) {
    void loadDefaultAvatars()
  } else {
    isLoadingDefaultAvatars.value = false
  }
}, {immediate: true})

// =============== 账号资料 ===============
// 说明：资料编辑包含昵称、手机与官方默认头像草稿，永不通过 SetSelfInfo 提交邮箱；头像加载失败回退为默认图。
const profileKeys = ['nickName', 'phone'] as const
type ProfileKey = typeof profileKeys[number]
const profileDraft = reactive<Record<ProfileKey, string>>({nickName: '', phone: ''})
const avatarUploadError = ref('')
const profileModerationFeedback = ref<ModerationFeedback | null>(null)
const registerModerationFeedback = ref<ModerationFeedback | null>(null)
const pendingAvatarPreviewUrl = ref('')
let avatarPreviewRequestSeq = 0
const avatarCropperOpen = ref(false)
const pendingAvatarFile = ref<File | null>(null)
const isUploadingAvatar = accountAvatarUploading

// =============== 头像异步审核与待审缩略图 ===============
// 说明：头像审核处于 pending / manual 时主体继续展示当前生效头像，仅在旁侧呈现轻提示与通过 Wails 安全拉取的待审缩略图；
//       审核为 rejected 时展示结构化原因与修正建议，引导重新选择合规头像或官方预设。
const avatarReview = accountAvatarReview
const isAvatarReviewPending = computed(() => (
  avatarReview.value?.status === 'pending' || avatarReview.value?.status === 'manual'
))
const isAvatarReviewRejected = computed(() => avatarReview.value?.status === 'rejected')
const avatarReviewBadgeText = computed(() => (
  avatarReview.value?.status === 'manual' ? '新头像人工复核中' : '新头像审核中'
))

watch(() => profileDraft.nickName, () => {
  if (profileModerationFeedback.value) profileModerationFeedback.value = null
})
watch(username, () => {
  if (registerModerationFeedback.value) registerModerationFeedback.value = null
})

watch(
  () => [props.open, isAuthenticated.value, accountSessionKey.value, mode.value] as const,
  ([open, authed, sessionKey, currentMode]) => {
    if (!open || !authed || !sessionKey) return
    if (currentMode === 'login' || currentMode === 'editProfile') {
      void refreshAccountAvatarReview().catch(() => {})
    }
  },
  {immediate: true},
)

watch(
  () => [
    props.open,
    isAuthenticated.value,
    accountSessionKey.value,
    avatarReview.value?.reviewId ?? 0,
    avatarReview.value?.status ?? '',
  ] as const,
  async ([open, authed, sessionKey, reviewId, status]) => {
    const seq = ++avatarPreviewRequestSeq
    if (!open || !authed || !sessionKey || (status !== 'pending' && status !== 'manual') || reviewId <= 0) {
      pendingAvatarPreviewUrl.value = ''
      return
    }
    try {
      const preview = await fetchAccountAvatarReviewPreview(reviewId)
      if (disposed || seq !== avatarPreviewRequestSeq) return
      pendingAvatarPreviewUrl.value = preview || ''
    } catch {
      if (!disposed && seq === avatarPreviewRequestSeq) {
        pendingAvatarPreviewUrl.value = ''
      }
    }
  },
  {immediate: true},
)
watch(avatarCropperOpen, (open) => {
  if (!open) pendingAvatarFile.value = null
})
const isLoadingUser = ref(false)
const needsUserRefresh = ref(false)
// 相对头像路径属于账号服务器，不能落到 Wails 本地资源根；编辑资料态优先使用未保存的官方头像预览草稿，先离屏预解码再切换。
const activeAvatarRaw = computed(() => (
  mode.value === 'editProfile' ? profileAvatarDraft.value : (user.value?.headerImg ?? '')
))
const avatarSource = computed(() => (
  resolveAvatarUrl(activeAvatarRaw.value, serverEffectiveAddress.value, serverAddressReady.value)
))
const {
  displayedUrl: renderedAvatarUrl,
  loading: avatarLoading,
  hasLoadedRemote: avatarHasLoadedRemote,
  failed: avatarFailed,
  handleRenderError: handleAvatarRenderError,
  markFailed: markAvatarFailed,
  retry: retryAvatarLoad,
} = usePreloadedAvatar(avatarSource, {
  identity: () => user.value?.ID,
})
// 初次加载远端头像未出图时隐藏兜底图只显细环 loading；已有图切往新图时柔和叠加载环无缝切换。
const isAvatarInitialLoading = computed(() => avatarLoading.value && !avatarHasLoadedRemote.value)
const isAvatarSwitching = computed(() => avatarLoading.value && avatarHasLoadedRemote.value)
// 会话在编辑资料、绑定邮箱、改密或打开窗口期间失效（401、切换服务器），平稳回到登录表单并清理敏感输入。
watch(isAuthenticated, (authenticated) => {
  if (!authenticated) {
    avatarUploadError.value = ''
    profileModerationFeedback.value = null
    registerModerationFeedback.value = null
    pendingAvatarPreviewUrl.value = ''
    avatarCropperOpen.value = false
    pendingAvatarFile.value = null
    profileAvatarDraft.value = ''
    pendingBindEmailTarget.value = false
    emailPrefilledFromLegacy.value = false
  }
  if (!authenticated && (mode.value === 'editProfile' || mode.value === 'changePassword' || mode.value === 'bindEmail')) {
    if (!signingOutAfterPasswordChange) invalidateSubmission()
    mode.value = 'login'
    clearSensitiveInputs()
    emailInput.value = ''
  }
})
watch(accountSessionKey, (key, previous) => {
  if (!previous || key === previous) return
  avatarCropperOpen.value = false
  if (mode.value !== 'bindEmail') return
  invalidateSubmission()
  clearSensitiveInputs()
  emailInput.value = ''
  emailPrefilledFromLegacy.value = false
  mode.value = accountNeedsPasswordChange.value ? 'changePassword' : 'login'
})
// 受保护接口返回 409/10001 时立即切到改密视图，恢复会话、绑定邮箱和资料编辑共用此入口。
watch(accountNeedsPasswordChange, (required) => {
  if (required && isAuthenticated.value) {
    pendingBindEmailTarget.value = false
    clearSensitiveInputs()
    mode.value = 'changePassword'
  }
})
// 若当前会话已检测到验证邮箱，则禁止停留在首次绑定视图，立即回到账号信息。
watch(verifiedEmail, (bound) => {
  if (bound && mode.value === 'bindEmail') {
    clearSensitiveInputs()
    mode.value = bindEmailReturnMode.value === 'editProfile' ? 'editProfile' : 'login'
  }
})
// 外部直接请求打开首次绑定邮箱时，等待账号资料就绪后自动进入绑定视图。
watch(user, (current) => {
  if (!pendingBindEmailTarget.value || !props.open || !current) return
  pendingBindEmailTarget.value = false
  if (!accountNeedsPasswordChange.value && !verifiedEmail.value) {
    startBindEmail('login')
  }
})
// 品牌区换位动画：切到注册时向左移出、从右侧移入；回到登录时向右移出、从左侧移入。
// 为空表示不播放，弹窗每次打开时重置，避免挂载时重放上一次的换位动画。
const artMotion = ref<'to-login' | 'to-register' | null>(null)

// =============== 品牌区电路动画 ===============
// 说明：弹窗只维护当前 SVG 走线和动画回调，分带几何与周期由本实例的生成器计算。
const {seedCircuitTraces, nextCircuitTrace} = createAccountCircuit()
const circuitTraces = ref<CircuitTrace[]>(seedCircuitTraces())
const circuitStyle = (trace: CircuitTrace) => ({
  '--circuit-cycle': `${trace.cycle}s`,
  '--circuit-delay': `${trace.delay}s`,
})
const circuitTipStyle = (trace: CircuitTrace) => ({offsetPath: `path('${trace.d}')`})

// 只响应整条走线的生命周期动画结束，子元素动画的冒泡事件忽略；scoped 样式会给关键帧名追加作用域后缀，故用前缀匹配
const handleCircuitEnd = (event: AnimationEvent, trace: CircuitTrace): void => {
  if (event.target !== event.currentTarget || !event.animationName.startsWith('account-circuit-life')) return
  const next = [...circuitTraces.value]
  next[trace.slot] = nextCircuitTrace(trace.slot)
  circuitTraces.value = next
}

// =============== 弹窗生命周期 ===============
// 说明：管理 Escape 关闭、验证码加载、外部目标子视图消费、首个输入框聚焦和页面滚动锁定。
const handleKeydown = (event: KeyboardEvent): void => {
  const card = modalCard.value
  if (!props.open || !card || avatarCropperOpen.value) return
  if (event.key === 'Escape' && !event.isComposing) {
    event.preventDefault()
    event.stopImmediatePropagation()
    emit('close')
  } else if (event.key === 'Tab') {
    const fields = Array.from(card.querySelectorAll<HTMLElement>('button, input, select, textarea, a[href], [tabindex]'))
      .filter(element => element.tabIndex >= 0 && !element.matches(':disabled') && element.getClientRects().length > 0
        && getComputedStyle(element).visibility === 'visible')
    const current = fields.indexOf(document.activeElement as HTMLElement)
    if (current < 0 || (event.shiftKey ? current === 0 : current === fields.length - 1)) {
      event.preventDefault()
      const nextField = fields[event.shiftKey ? fields.length - 1 : 0] ?? card
      nextField.focus()
    }
  }
}

// 表单之外的账号概览也要接管焦点，使 Escape 和 Tab 保持在当前模态层内。
const focusModal = (): void => { (firstField.value ?? modalCard.value)?.focus({preventScroll: true}) }

const applyExternalModalTarget = (): boolean => {
  const target = consumeAccountModalTarget()
  if (target !== 'bindEmail') return false
  if (!isAuthenticated.value || accountNeedsPasswordChange.value) return false
  if (!user.value) {
    pendingBindEmailTarget.value = true
    return false
  }
  if (verifiedEmail.value) {
    message.info('当前账号已绑定验证邮箱。')
    return false
  }
  startBindEmail('login')
  return true
}

watch(
  [() => props.open, accountModalRequestCount],
  async ([open, reqCount], prev) => {
    const prevOpen = prev?.[0] ?? false
    const prevReqCount = prev?.[1] ?? 0
    if (open && prevOpen) {
      // 弹窗已打开时外部再次请求进入特定子视图（如个人主页点击绑定邮箱），直接消费并切换。
      if (reqCount !== prevReqCount && applyExternalModalTarget()) {
        await nextTick()
        if (props.open) focusModal()
      }
      return
    }
    document.body.classList.toggle('account-modal-open', open)
    if (!open) {
      pendingBindEmailTarget.value = false
      profileAvatarDraft.value = ''
      invalidateSubmission()
      clearSensitiveInputs()
      if (!isUploadingAvatar.value) {
        avatarCropperOpen.value = false
        pendingAvatarFile.value = null
      }
      const restoreFocus = previousFocus
      previousFocus = null
      await nextTick()
      if (!props.open && restoreFocus?.isConnected) restoreFocus.focus({preventScroll: true})
      return
    }
    previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    // 弹窗重新打开时重置选盘历史失败态，避免上次短暂断网残留旧兜底图。
    avatarPickerResetKey.value += 1
    // 启动引导可能因后端尚未初始化而超时；打开账号入口时重新启动一次，随后由会话状态决定展示登录或资料。
    if (!accountSessionReady.value) void bootstrapAccountSession()
    void loadServerAddress().catch(() => { markAvatarFailed() })
    artMotion.value = null
    circuitTraces.value = seedCircuitTraces()
    if (accountNeedsPasswordChange.value) mode.value = 'changePassword'
    // 重新打开时先回到账号信息或登录，再消费外部目标子视图（如从个人主页直接进入首次绑定邮箱），避免双 watcher 竞态。
    if (canLeavePasswordChange.value && (mode.value === 'editProfile' || mode.value === 'changePassword' || mode.value === 'bindEmail')) {
      mode.value = 'login'
    }
    if (!isAuthenticated.value && mode.value === 'resetPassword') {
      mode.value = 'login'
    }
    applyExternalModalTarget()
    // 已持有 token 但尚未验证、资料缺失或上次同步离线时，打开账号入口即走统一刷新，不再要求用户额外点击。
    if (isAuthenticated.value && !accountIsSyncing.value && (accountSessionStatus.value !== 'authenticated' || !user.value || needsUserRefresh.value)) {
      void reloadUser()
    }
    await nextTick()
    if (props.open) focusModal()
  },
  {immediate: true},
)

// 品牌区只在未登录的注册模式位于右侧，其余模式（登录、重置密码、改密、首次绑定邮箱、账号信息）位于左侧；仅跨越两侧时播放换位动画
watch(mode, (next, prev) => {
  if (next === 'editProfile' || prev === 'editProfile') {
    artMotion.value = null
    return
  }
  if (isAuthenticated.value) {
    artMotion.value = null
    return
  }
  const wasRight = prev === 'register'
  const isRight = next === 'register'
  if (wasRight !== isRight) {
    artMotion.value = isRight ? 'to-register' : 'to-login'
  }
})

window.addEventListener('keydown', handleKeydown, true)
onBeforeUnmount(() => {
  disposed = true
  captchaRequestSeq += 1
  defaultAvatarsRequestSeq += 1
  invalidateSubmission()
  stopCooldownTimer()
  clearSensitiveInputs()
  document.body.classList.remove('account-modal-open')
  window.removeEventListener('keydown', handleKeydown, true)
})

// =============== 模式切换与验证码 ===============
// 说明：登录、注册与重置密码切换时清空密码和验证码草稿并刷新一次性图形验证码；
//       登录切注册时若输入含 @ 则清空，登录切忘记密码时若输入为有效邮箱且找回邮箱为空则自动预填。
const toggleMode = (): void => {
  if (isSubmitting.value) return
  const nextMode = mode.value === 'login' ? 'register' : 'login'
  if (nextMode === 'register' && username.value.includes('@')) {
    username.value = ''
  }
  registerModerationFeedback.value = null
  mode.value = nextMode
  clearSensitiveInputs()
  emailPrefilledFromLegacy.value = false
}

const startResetPassword = (): void => {
  if (isSubmitting.value) return
  if (!emailInput.value.trim() && isEmailLocallyValid(username.value)) {
    emailInput.value = normalizeAccountEmail(username.value)
  }
  mode.value = 'resetPassword'
  clearSensitiveInputs()
  emailPrefilledFromLegacy.value = false
}

const backToLogin = (): void => {
  if (isSubmitting.value) return
  mode.value = 'login'
  clearSensitiveInputs()
  emailPrefilledFromLegacy.value = false
}

async function refreshCaptcha(): Promise<void> {
  const scope = captchaScope.value
  if (!scope) return
  const revision = serverRevision
  const request = ++captchaRequestSeq
  const isCurrent = (): boolean => !disposed && request === captchaRequestSeq && scope === captchaScope.value && revision === serverRevision
  isRefreshingCaptcha.value = true
  captchaInfo.value = null
  captchaValue.value = ''
  try {
    const next = await fetchCaptcha()
    if (isCurrent()) captchaInfo.value = next
  } catch (error) {
    if (isCurrent()) message.error(`验证码加载失败：${error instanceof Error ? error.message : String(error)}`)
  } finally {
    if (isCurrent()) isRefreshingCaptcha.value = false
  }
}

const isEmailLocallyValid = (raw: string): boolean => {
  const normalized = normalizeAccountEmail(raw)
  return Boolean(normalized)
    && new TextEncoder().encode(normalized).length <= 254
    && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(normalized)
}

const isEmailCodeLocallyValid = (raw: string): boolean => /^\d{6}$/.test(raw.trim())

// =============== 邮箱验证码发送 ===============
// 说明：统一发送注册、找回和首次绑定验证码，匿名请求独占一次性图形码。
// 边界：回执按原服务器及会话登记冷却，只有当前表单显示提示，找回回执保持中性。
const requestEmailVerificationCode = async (): Promise<void> => {
  const scope = activeEmailCooldownScope.value
  const key = activeEmailKey.value
  if (!scope || !key || inFlightEmailCodes.has(key) || isSubmitting.value || activeEmailCooldownSeconds.value > 0) return

  const normalizedEmail = normalizeAccountEmail(emailInput.value)
  if (!isEmailLocallyValid(normalizedEmail)) {
    message.warning('请输入有效的邮箱地址。')
    return
  }

  const requiresGraphicCaptcha = scope === 'register' || scope === 'reset'
  const initialCaptchaScope = captchaScope.value
  const sentCaptchaId = captchaInfo.value?.captchaId ?? ''
  const sentCaptchaValue = captchaValue.value.trim()
  if (requiresGraphicCaptcha && (!sentCaptchaId || !sentCaptchaValue)) {
    message.warning('发码前请先输入图形验证码。')
    return
  }

  const requestSeq = ++emailCodeRequestSeq
  const revision = serverRevision
  const bindingSession = accountSessionKey.value
  const isSameScope = (): boolean => !disposed && revision === serverRevision
    && (scope === 'bindEmail' ? bindingSession === accountSessionKey.value : !isAuthenticated.value)
  const isCurrentRequest = (): boolean => (
    requestSeq === emailCodeRequestSeq
    && props.open
    && key === activeEmailKey.value
    && isSameScope()
  )
  inFlightEmailCodes.add(key)
  if (requiresGraphicCaptcha) {
    captchaInfo.value = null
    captchaValue.value = ''
  }
  try {
    if (scope === 'bindEmail') {
      const receipt = await sendBindEmailCode(normalizedEmail)
      const waitSeconds = receipt.retryAfterSeconds > 0 ? receipt.retryAfterSeconds : 60
      if (isSameScope()) startEmailCooldown(key, waitSeconds)
      if (!isCurrentRequest()) return
      const expireText = formatDurationText(receipt.expiresInSeconds || 600)
      emailCodeSentHint.value = `验证码已发送至该邮箱，${expireText}内有效。`
      message.success('绑定验证码已发送，请查收邮件。')
    } else {
      const receipt = await sendEmailCode({
        purpose: scope,
        email: normalizedEmail,
        captchaId: sentCaptchaId,
        captcha: sentCaptchaValue,
      })
      const waitSeconds = receipt.retryAfterSeconds > 0 ? receipt.retryAfterSeconds : 60
      if (isSameScope()) startEmailCooldown(key, waitSeconds)
      if (!isCurrentRequest()) return
      const expireText = formatDurationText(receipt.expiresInSeconds || 600)
      if (scope === 'reset') {
        emailCodeSentHint.value = `若该邮箱已绑定有效账号，验证码已发送（${expireText}内有效，${waitSeconds} 秒后可重发）。`
        message.success('若该邮箱已绑定有效账号，验证码已发送，请查收邮件。')
      } else {
        emailCodeSentHint.value = `验证码已发送至该邮箱，${expireText}内有效。`
        message.success('邮箱验证码已发送，请查收邮件。')
      }
    }
  } catch (error) {
    if (error instanceof AccountApiError) {
      if (error.reason === 'rateLimited' && error.retryAfterSeconds > 0 && isSameScope()) {
        startEmailCooldown(key, error.retryAfterSeconds)
      }
      if (!isCurrentRequest()) return
      if (error.reason === 'rateLimited' && error.retryAfterSeconds > 0) {
        message.warning(`${error.message}（约 ${error.retryAfterSeconds} 秒后可重试）`)
      } else if (scope === 'bindEmail' && error.reason === 'emailAlreadyBound') {
        void refreshAccountSession({force: true, reason: 'email-already-bound'})
        clearSensitiveInputs()
        mode.value = bindEmailReturnMode.value === 'editProfile' ? 'editProfile' : 'login'
        message.info(error.message)
      } else if (accountNeedsPasswordChange.value) {
        clearSensitiveInputs()
        mode.value = 'changePassword'
      } else {
        message.error(error.message)
      }
    } else if (isCurrentRequest()) {
      message.error(error instanceof Error ? error.message : String(error))
    }
  } finally {
    inFlightEmailCodes.delete(key)
    // 有新图或另一轮刷新在途时，旧发码请求不接管当前验证码。
    if (requiresGraphicCaptcha && isSameScope() && captchaScope.value === initialCaptchaScope
      && !captchaInfo.value && !isRefreshingCaptcha.value) {
      await refreshCaptcha()
    }
  }
}

const formatAccountSubmitError = (error: unknown): string => {
  if (!(error instanceof AccountApiError)) {
    return error instanceof Error ? error.message : String(error)
  }
  if (error.reason === 'rateLimited' && error.retryAfterSeconds > 0) {
    return `${error.message}（约 ${error.retryAfterSeconds} 秒后可重试）`
  }
  if (error.reason === 'invalidEmailCode') {
    return '邮箱验证码无效或已过期，请核对 6 位验证码或重新发送。'
  }
  if (error.reason === 'invalidPassword') {
    return '新密码不符合安全策略（至少 8 位且含两类字符，不含用户名或常见弱口令），请修改后重试。'
  }
  return error.message
}

// =============== 表单提交 ===============
// 说明：按契约执行用户名/已绑定邮箱登录、邮箱验证注册、邮箱重置密码、首次绑定邮箱与原密码改密；敏感输入成功后立即清空。
const submit = async (): Promise<void> => {
  if (isSubmitting.value || isSendingEmailCode.value) return

  if (mode.value === 'bindEmail') {
    const normalizedEmail = normalizeAccountEmail(emailInput.value)
    const code = emailCode.value.trim()
    if (!isEmailLocallyValid(normalizedEmail)) {
      message.warning('请输入有效的邮箱地址。')
      return
    }
    if (!isEmailCodeLocallyValid(code)) {
      message.warning('请输入 6 位数字邮箱验证码。')
      return
    }
    const reqSeq = ++submitRequestSeq
    isSubmitting.value = true
    try {
      await bindAccountEmail(normalizedEmail, code)
      if (reqSeq !== submitRequestSeq) return
      clearSensitiveInputs()
      emailPrefilledFromLegacy.value = false
      message.success('邮箱已验证并绑定。')
      mode.value = bindEmailReturnMode.value === 'editProfile' ? 'editProfile' : 'login'
    } catch (error) {
      if (reqSeq !== submitRequestSeq) return
      if (error instanceof AccountApiError && error.reason === 'emailAlreadyBound') {
        void refreshAccountSession({force: true, reason: 'email-already-bound'})
        clearSensitiveInputs()
        mode.value = bindEmailReturnMode.value === 'editProfile' ? 'editProfile' : 'login'
        message.info(error.message)
      } else if (accountNeedsPasswordChange.value) {
        clearSensitiveInputs()
        mode.value = 'changePassword'
      } else {
        message.error(formatAccountSubmitError(error))
      }
    } finally {
      isSubmitting.value = false
    }
    return
  }

  if (mode.value === 'resetPassword') {
    const normalizedEmail = normalizeAccountEmail(emailInput.value)
    const code = emailCode.value.trim()
    if (!isEmailLocallyValid(normalizedEmail)) {
      message.warning('请输入有效的已验证邮箱。')
      return
    }
    if (!isEmailCodeLocallyValid(code)) {
      message.warning('请输入 6 位数字邮箱验证码。')
      return
    }
    if (!newPassword.value) {
      message.warning('请输入新密码。')
      return
    }
    if (newPassword.value !== confirmPassword.value) {
      message.warning('两次输入的新密码不一致。')
      return
    }
    if (!isPasswordLocallyValid(newPassword.value, '')) {
      message.warning('新密码至少 8 位，且需包含字母、数字、符号中的两类，不含空白字符。')
      return
    }
    const reqSeq = ++submitRequestSeq
    isSubmitting.value = true
    try {
      await resetAccountPassword({
        email: normalizedEmail,
        emailCode: code,
        newPassword: newPassword.value,
      })
      if (reqSeq !== submitRequestSeq) return
      clearSensitiveInputs()
      emailInput.value = ''
      mode.value = 'login'
      message.success('密码已重置，请使用用户名或邮箱和新密码重新登录。')
    } catch (error) {
      if (reqSeq !== submitRequestSeq) return
      message.error(formatAccountSubmitError(error))
    } finally {
      isSubmitting.value = false
    }
    return
  }

  const accountName = username.value.trim()
  const isLoginEmail = mode.value === 'login' && accountName.includes('@')
  if (mode.value === 'login' && !accountName) {
    message.warning('请输入用户名或邮箱。')
    return
  }
  if (mode.value === 'register' && !accountName) {
    message.warning('请输入用户名。')
    return
  }
  if (isLoginEmail && !isEmailLocallyValid(accountName)) {
    message.warning('请输入有效的邮箱地址。')
    return
  }
  if (mode.value !== 'changePassword' && !password.value) {
    message.warning('请输入密码。')
    return
  }
  if (mode.value === 'changePassword' && !password.value) {
    message.warning('请输入当前密码。')
    return
  }
  if (mode.value === 'register' && !/^[A-Za-z][A-Za-z0-9_]{3,31}$/.test(accountName)) {
    message.warning('用户名需以字母开头，长度为 4 至 32 位字母、数字或下划线。')
    return
  }
  if (mode.value === 'register' && ['admin', 'root', 'system', 'test'].includes(accountName.toLowerCase())) {
    message.warning('该用户名为系统保留，请更换。')
    return
  }
  if (mode.value === 'register' && !isEmailLocallyValid(emailInput.value)) {
    message.warning('请输入有效的邮箱地址。')
    return
  }
  if (mode.value === 'register' && !isEmailCodeLocallyValid(emailCode.value)) {
    message.warning('请输入 6 位数字邮箱验证码。')
    return
  }
  if (mode.value === 'register' && password.value !== confirmPassword.value) {
    message.warning('两次输入的密码不一致。')
    return
  }
  if (mode.value === 'register' && !isPasswordLocallyValid(password.value, accountName)) {
    message.warning('密码至少 8 位，且需包含字母、数字、符号中的两类，不含空白字符或用户名。')
    return
  }
  if (mode.value === 'changePassword' && newPassword.value !== confirmPassword.value) {
    message.warning('两次输入的新密码不一致。')
    return
  }
  if (mode.value === 'changePassword' && !isPasswordLocallyValid(newPassword.value, passwordAccountName.value)) {
    message.warning('新密码至少 8 位，且需包含字母、数字、符号中的两类，不含空白字符或用户名。')
    return
  }
  const usedLoginCaptcha = mode.value === 'login' && requiresCaptcha.value
  if (usedLoginCaptcha && (!captchaInfo.value || !captchaValue.value.trim())) {
    message.warning('请输入验证码。')
    return
  }

  const reqSeq = ++submitRequestSeq
  isSubmitting.value = true
  registerModerationFeedback.value = null
  try {
    if (mode.value === 'register') {
      const selectedHeaderImg = registerAvatarUrl.value.trim()
      await registerAccount({
        username: accountName,
        password: password.value,
        email: normalizeAccountEmail(emailInput.value),
        emailCode: emailCode.value.trim(),
        ...(selectedHeaderImg ? {headerImg: selectedHeaderImg} : {}),
      })
      if (reqSeq !== submitRequestSeq) return
      message.success('注册成功，请登录。')
      clearSensitiveInputs()
      registerAvatarUrl.value = ''
      emailInput.value = ''
      mode.value = 'login'
      return
    }

    if (mode.value === 'changePassword') {
      const owner = user.value?.ID
      const revision = serverRevision
      await changeAccountPassword(password.value, newPassword.value)
      // 关闭弹窗只取消界面回执；已完成的改密仍应登出原账号。
      if (revision !== serverRevision || !isAuthenticated.value || owner !== user.value?.ID) return
      signingOutAfterPasswordChange = true
      try {
        await logoutAccount()
      } catch {
        // 密码已修改且本地会话已由 logoutAccount 清除，继续要求重新登录。
      } finally {
        signingOutAfterPasswordChange = false
      }
      if (reqSeq !== submitRequestSeq) return
      clearSensitiveInputs()
      mode.value = 'login'
      message.success('密码已修改，请重新登录。')
      return
    }

    const loginIdentifier = isLoginEmail ? normalizeAccountEmail(accountName) : accountName
    const result = await loginAccount({
      username: loginIdentifier,
      password: password.value,
      ...(usedLoginCaptcha && captchaInfo.value
        ? {captcha: captchaValue.value.trim(), captchaId: captchaInfo.value.captchaId}
        : {}),
    })
    if (reqSeq !== submitRequestSeq) return
    clearSensitiveInputs()
    if (result.needChangePassword) {
      mode.value = 'changePassword'
      message.warning('此账号需要先修改密码。')
      return
    }
    // 登录响应已包含服务器确认的用户与主体；写操作完成后的本地快照同步会更新全局会话，不需要再手动拉取一次资料。
    message.success('登录成功。')
    emit('close')
  } catch (error) {
    if (reqSeq !== submitRequestSeq) return
    const blocked = (error instanceof AccountApiError ? error.moderation : null) ?? parseModerationFeedback(error)
    if (mode.value === 'register' && blocked) {
      registerModerationFeedback.value = blocked
    }
    if (accountNeedsPasswordChange.value) {
      clearSensitiveInputs()
      mode.value = 'changePassword'
    } else if (!(mode.value === 'register' && blocked)) {
      message.error(formatAccountSubmitError(error))
    }
    if (usedLoginCaptcha) await refreshCaptcha()
  } finally {
    isSubmitting.value = false
  }
}

const isPasswordLocallyValid = (value: string, accountName: string): boolean => {
  const classes = [/\p{L}/u.test(value), /\p{Nd}/u.test(value), /[\p{P}\p{S}]/u.test(value)]
  const commonPasswords = new Set(['password123', '12345678', 'admin123'])
  return new TextEncoder().encode(value).length <= 72
    && Array.from(value).length >= 8
    && classes.filter(Boolean).length >= 2
    && !/[\p{White_Space}\p{Cc}]/u.test(value)
    && !(accountName && value.toLowerCase().includes(accountName.toLowerCase()))
    && !commonPasswords.has(value.toLowerCase())
}

// =============== 账号信息子视图 ===============
// 说明：编辑资料、首次绑定邮箱与自愿改密都从账号信息进入，返回时清空密码与验证码输入，不保留敏感草稿。
async function reloadUser(): Promise<void> {
  if (isLoadingUser.value) return
  isLoadingUser.value = true
  try {
    const result = await refreshAccountSession({force: true, reason: 'account-modal'})
    if (result.status === 'passwordRequired') {
      needsUserRefresh.value = false
      return
    }
    if (!result.ok || !user.value) throw new Error(result.message || '账号信息读取失败')
    needsUserRefresh.value = false
  } catch (error) {
    message.error(`账号信息读取失败：${error instanceof Error ? error.message : String(error)}`)
  } finally {
    isLoadingUser.value = false
  }
}

const startEditProfile = (): void => {
  const current = user.value
  if (!current) return
  for (const key of profileKeys) profileDraft[key] = current[key] ?? ''
  profileAvatarDraft.value = current.headerImg ?? ''
  avatarUploadError.value = ''
  profileModerationFeedback.value = null
  retryAvatarLoad()
  mode.value = 'editProfile'
}

const startBindEmail = (returnTo: 'login' | 'editProfile' = 'login'): void => {
  if (!user.value || verifiedEmail.value || isSubmitting.value || isSendingEmailCode.value) return
  clearSensitiveInputs()
  bindEmailReturnMode.value = returnTo
  const legacy = legacyUnverifiedEmail.value
  emailInput.value = legacy
  emailPrefilledFromLegacy.value = Boolean(legacy)
  mode.value = 'bindEmail'
}

const leaveBindEmail = (): void => {
  if (isSubmitting.value) return
  clearSensitiveInputs()
  emailPrefilledFromLegacy.value = false
  if (bindEmailReturnMode.value === 'editProfile' && user.value) {
    for (const key of profileKeys) profileDraft[key] = user.value[key] ?? ''
    profileAvatarDraft.value = user.value.headerImg ?? ''
    mode.value = 'editProfile'
    return
  }
  mode.value = 'login'
}

// 账号资料和裁剪弹窗共用同一个选图入口，取消时保留当前裁剪。
const {pick: changeAvatar, picking: isPickingAvatar} = useCropImagePicker(
  'avatar',
  () => props.open && isAuthenticated.value && !isSubmitting.value && !isUploadingAvatar.value
    ? `${accountSessionKey.value}:${mode.value}:${avatarCropperOpen.value}`
    : undefined,
  (file) => {
    avatarUploadError.value = ''
    pendingAvatarFile.value = file
    avatarCropperOpen.value = true
  },
)

const uploadCroppedAvatar = async (file: File): Promise<void> => {
  if (isSubmitting.value || isUploadingAvatar.value) return
  avatarUploadError.value = ''
  try {
    const {user: updatedUser, pendingAvatar} = await uploadAccountAvatar(file)
    // 同步已生效头像并清空未保存的预设草稿，待审时服务端返回原头像。
    profileAvatarDraft.value = updatedUser?.headerImg ?? user.value?.headerImg ?? ''
    retryAvatarLoad()
    avatarCropperOpen.value = false
    pendingAvatarFile.value = null
    message.success(pendingAvatar ? '头像已提交审核。' : '头像已上传并保存。')
  } catch (error) {
    avatarUploadError.value = `头像上传失败：${error instanceof Error ? error.message : String(error)} 可重新选择图片重试。`
    message.error(avatarUploadError.value)
  }
}

const startChangePassword = (): void => {
  clearSensitiveInputs()
  mode.value = 'changePassword'
}

const backToProfile = (): void => {
  if (isSubmitting.value || isSendingEmailCode.value) return
  clearSensitiveInputs()
  profileAvatarDraft.value = ''
  profileModerationFeedback.value = null
  emailPrefilledFromLegacy.value = false
  mode.value = 'login'
}

// saveProfile 提交昵称、手机号与官方默认头像草稿中的变化字段；永不经 SetSelfInfo 提交邮箱。
const saveProfile = async (): Promise<void> => {
  if (isSubmitting.value || isUploadingAvatar.value) return
  const current = user.value
  const next = Object.fromEntries(profileKeys.map((key) => [key, profileDraft[key].trim()])) as Record<ProfileKey, string>
  const nickLength = Array.from(next.nickName).length
  if (!nickLength || nickLength > 32) {
    message.warning('昵称需填写 1 至 32 个字符。')
    return
  }
  if (next.phone && (next.phone.length > 32 || !/^[0-9+ ()-]+$/.test(next.phone) || !/[0-9]/.test(next.phone))) {
    message.warning('请输入有效的手机号。')
    return
  }
  const changes: Partial<Record<ProfileKey | 'headerImg', string>> = {}
  for (const key of profileKeys) {
    if (next[key] !== (current?.[key] ?? '')) changes[key] = next[key]
  }
  const nextAvatar = profileAvatarDraft.value.trim()
  if (nextAvatar && !isSameAvatarPath(nextAvatar, current?.headerImg)) {
    changes.headerImg = nextAvatar
  }
  if (!Object.keys(changes).length) {
    message.info('资料没有变化。')
    profileAvatarDraft.value = ''
    mode.value = 'login'
    return
  }

  isSubmitting.value = true
  profileModerationFeedback.value = null
  try {
    // updateSelfInfo 内部完成统一刷新；返回空表示资料已保存但最新用户读取失败。
    const updated = await updateSelfInfo(changes)
    needsUserRefresh.value = !updated
    if (!updated) message.warning('资料已保存，最新信息读取失败，请重新打开账号窗口重试。')
    else message.success('资料已更新。')
    profileAvatarDraft.value = ''
    mode.value = isAuthenticated.value && accountNeedsPasswordChange.value ? 'changePassword' : 'login'
  } catch (error) {
    const blocked = (error instanceof AccountApiError ? error.moderation : null) ?? parseModerationFeedback(error)
    if (blocked) {
      profileModerationFeedback.value = blocked
    } else {
      message.error(error instanceof Error ? error.message : String(error))
    }
  } finally {
    isSubmitting.value = false
  }
}

const signOut = async (): Promise<void> => {
  try {
    await logoutAccount()
    clearSensitiveInputs()
    emailInput.value = ''
    message.success('已退出登录。')
    mode.value = 'login'
  } catch (error) {
    message.error(error instanceof Error ? error.message : String(error))
  }
}
</script>

<template>
  <!-- ~ 账号登录注册弹窗 -->
  <!-- * 说明：登录、注册、重置密码、首次绑定邮箱与账号概览使用品牌分栏；编辑资料使用独立居中表单，隐藏品牌装饰 -->
  <!-- * 交互：点击遮罩或关闭按钮退出，切换模式清空敏感草稿，Enter 提交当前表单，Escape 关闭弹窗 -->
  <!-- * 依赖：依赖 open、account 全局响应式状态与 useMessage -->
  <!-- * 边界：只经 Wails 账号服务调用服务器，token、密码与验证码不持久化；绑定后邮箱只读，无解绑/换绑入口 -->
  <Teleport to="body">
  <Transition name="account-modal">
    <div v-if="open" class="account-modal-backdrop" @pointerdown.self="emit('close')">
      <section
        ref="modalCard"
        class="account-modal-card"
        :class="{'is-register': isRegisterLayout}"
        role="dialog"
        aria-modal="true"
        tabindex="-1"
        :aria-labelledby="titleId"
        @pointerdown.stop
      >
        <button type="button" class="account-close" :class="{'is-edit-profile-close': mode === 'editProfile'}" aria-label="关闭" title="关闭" @click="emit('close')">
          <X :size="18" :stroke-width="1.8" />
        </button>

        <!-- ~ 编辑切换：概览与品牌区短距退出后移入编辑视图，返回时沿原路恢复；两段总时长为 460ms -->
        <Transition :name="viewTransitionName" mode="out-in" @after-enter="firstField?.focus()">
        <div :key="mode === 'editProfile' ? 'edit' : 'overview'" class="account-modal-view" :class="{'is-edit-profile': mode === 'editProfile'}">
        <!-- ~ 品牌区：渐变底色 + 电路脉冲线条 -->
        <div v-if="mode !== 'editProfile'" class="account-art" :class="artMotion ? `is-moving-${artMotion}` : ''" aria-hidden="true">
          <svg class="account-circuit" viewBox="0 0 320 580" preserveAspectRatio="xMidYMid slice">
            <!-- 每条走线以 id 作 key：重新生成即重新挂载，动画从头播放 -->
            <g v-for="trace in circuitTraces" :key="trace.id" class="account-circuit-line" :style="circuitStyle(trace)" @animationend="handleCircuitEnd($event, trace)">
              <path class="account-circuit-trace" :d="trace.d" pathLength="100" />
              <!-- 光晕与脉冲共用路径和时序：宽而淡的描边代替逐帧 drop-shadow 滤镜 -->
              <path class="account-circuit-pulse is-glow" :d="trace.d" pathLength="100" />
              <path class="account-circuit-pulse" :d="trace.d" pathLength="100" />
              <circle class="account-circuit-tip" r="2" :style="circuitTipStyle(trace)" />
              <circle class="account-circuit-ring" :cx="trace.end[0]" :cy="trace.end[1]" r="2.5" />
              <circle class="account-circuit-node" :cx="trace.end[0]" :cy="trace.end[1]" r="2.5" />
            </g>
          </svg>
          <div class="account-art-copy">
            <span class="account-art-kicker">DYSON SPHERE BOX</span>
            <strong>让每一次建造，<br />都有自己的轨道。</strong>
          </div>
        </div>

        <!-- ~ 账号表单区 -->
        <div class="account-form-panel">
          <Transition :name="formTransitionName">
            <div :key="isShowingProfile ? 'profile' : mode" class="account-form-inner">
              <div class="account-form-heading">
                <h2 v-if="isShowingProfile" id="account-profile-title">账号信息</h2>
                <h2 v-else-if="mode === 'login'" id="account-login-title">欢迎回来</h2>
                <h2 v-else-if="mode === 'register'" id="account-register-title">创建账号</h2>
                <h2 v-else-if="mode === 'resetPassword'" id="account-reset-title">重置密码</h2>
                <h2 v-else-if="mode === 'bindEmail'" id="account-bind-email-title">首次绑定邮箱</h2>
                <h2 v-else-if="mode === 'changePassword'" id="account-password-title">修改密码</h2>
                <h2 v-else id="account-edit-title">编辑资料</h2>
                <p v-if="isShowingProfile">管理你的工程师档案与登录安全。</p>
                <p v-else-if="mode === 'login'">使用用户名或已绑定邮箱登录后继续管理你的戴森球工程。</p>
                <p v-else-if="mode === 'register'">通过邮箱验证码创建你的工程师档案。</p>
                <p v-else-if="mode === 'resetPassword'">仅支持此前验证过的邮箱；历史未验证邮箱不可用，若无法找回请联系管理员。</p>
                <p v-else-if="mode === 'bindEmail'">验证并绑定邮箱后可用于找回密码，绑定后不可修改或解绑。</p>
                <p v-else-if="mode === 'changePassword'">设置新密码后需要重新登录。</p>
                <p v-else>昵称会在联机大厅与房间中显示。</p>
                <!-- ~ 会话过期提示：服务器明确拒绝原 token 后展示，仅用于登录视图 -->
                <p v-if="!isShowingProfile && mode === 'login' && accountSessionStatus === 'expired'" class="account-session-expired" role="status">
                  {{ accountLastError || '登录状态已失效，请重新登录。' }}
                </p>
              </div>

              <!-- ~ 账号概览 -->
              <!-- * 说明：展示头像、昵称、已验证邮箱只读状态或首次绑定入口，以及资料/改密/退出操作 -->
              <!-- * 交互：未绑定验证邮箱时可进入首次绑定；已绑定时仅只读展示，不提供解绑或换绑 -->
              <!-- * 依赖：user、verifiedEmail、accountAutoLoginInProgress -->
              <!-- * 边界：未同步到 user 时隐藏邮箱状态行，提供重新验证按钮 -->
              <div v-if="isShowingProfile" class="account-profile">
                <div class="account-profile-card">
                  <span class="account-avatar" :class="{'is-loading': avatarLoading}" :aria-busy="avatarLoading || undefined" aria-hidden="true">
                    <img
                      v-if="!isAvatarInitialLoading"
                      :src="renderedAvatarUrl"
                      :class="{'is-switching': isAvatarSwitching}"
                      alt=""
                      referrerpolicy="no-referrer"
                      @error="handleAvatarRenderError"
                    />
                    <span v-if="avatarLoading" class="account-avatar-loader" :class="{'is-overlay': isAvatarSwitching}">
                      <svg class="account-avatar-spinner" viewBox="0 0 24 24" fill="none">
                        <circle class="account-avatar-spinner-track" cx="12" cy="12" r="9.5" />
                        <path class="account-avatar-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
                      </svg>
                    </span>
                  </span>
                  <div class="account-profile-identity">
                    <div class="account-identity-heading">
                      <strong :title="displayName">{{ displayName || ((isLoadingUser || accountAutoLoginInProgress) ? '正在自动登录验证…' : '暂未连接账号服务器') }}</strong>
                      <span v-if="isAvatarReviewPending" class="account-avatar-review-pill">
                        <Clock3 :size="11" :stroke-width="2" aria-hidden="true" />
                        <span>{{ avatarReviewBadgeText }}</span>
                      </span>
                    </div>
                    <span v-if="user?.userName">@{{ user.userName }}</span>
                    <span v-else-if="accountSessionStatus === 'offline'">{{ accountLastError || '网络恢复后将自动重连，也可手动重试。' }}</span>
                  </div>
                </div>

                <!-- ~ 头像异步审核状态条：待审展示待审缩略图与同步说明；未通过展示原因与修正建议 -->
                <div v-if="user && isAvatarReviewPending" class="account-avatar-pending-strip" role="status">
                  <img
                    v-if="pendingAvatarPreviewUrl"
                    :src="pendingAvatarPreviewUrl"
                    class="account-pending-thumb"
                    alt="待审核的新头像缩略图"
                  />
                  <div class="account-pending-copy">
                    <strong>{{ avatarReviewBadgeText }}</strong>
                    <span>通过后自动更新，结果同步至消息中心</span>
                  </div>
                </div>

                <ModerationGuidanceCard
                  v-else-if="user && isAvatarReviewRejected && avatarReview"
                  :tone="avatarReview.rejectKind === 'quality' ? 'revision' : 'violation'"
                  title="新头像审核未通过"
                  :reason="avatarReview.reason || '当前提交的自定义头像未通过审核，请重新选择合规头像。'"
                  :suggestions="avatarReview.suggestions"
                  :issue-tags="avatarReview.issueTags"
                  compact
                  role="status"
                >
                  <template #actions>
                    <button type="button" class="account-inline-action" @click="startEditProfile">重新选择头像</button>
                  </template>
                </ModerationGuidanceCard>

                <!-- ~ 邮箱验证状态行：已绑定只读，未绑定提供首次绑定入口 -->
                <div v-if="user" class="account-email-banner" :class="{'is-verified': Boolean(verifiedEmail)}">
                  <ShieldCheck v-if="verifiedEmail" :size="15" :stroke-width="1.9" class="account-email-banner-icon is-verified" aria-hidden="true" />
                  <Mail v-else :size="15" :stroke-width="1.8" class="account-email-banner-icon" aria-hidden="true" />
                  <div class="account-email-banner-copy">
                    <span v-if="verifiedEmail" class="account-email-banner-value" :title="`${verifiedEmail}（已验证，不可修改）`">{{ verifiedEmail }}</span>
                    <span v-else class="account-email-banner-value is-unbound" :title="legacyUnverifiedEmail ? `历史资料邮箱：${legacyUnverifiedEmail}（未验证）` : '尚未绑定验证邮箱'">
                      {{ legacyUnverifiedEmail ? `${legacyUnverifiedEmail}（未验证）` : '未绑定验证邮箱' }}
                    </span>
                  </div>
                  <span v-if="verifiedEmail" class="account-verified-badge">已验证</span>
                  <button v-else type="button" class="account-inline-action" @click="startBindEmail('login')">
                    首次绑定
                  </button>
                </div>

                <div class="account-profile-actions">
                  <button
                    v-if="!user && !isLoadingUser && !accountAutoLoginInProgress"
                    type="button"
                    class="account-secondary"
                    @click="reloadUser"
                  >
                    <RefreshCw :size="15" :stroke-width="1.8" /><span>重新验证</span>
                  </button>
                  <button v-else type="button" class="account-secondary" :disabled="!user" @click="startEditProfile">
                    <PencilLine :size="15" :stroke-width="1.8" /><span>编辑资料</span>
                  </button>
                  <button type="button" class="account-secondary" @click="startChangePassword">
                    <LockKeyhole :size="15" :stroke-width="1.8" /><span>修改密码</span>
                  </button>
                </div>
                <button type="button" class="account-secondary account-signout" @click="signOut">
                  <span>退出登录</span>
                  <LogOut :size="16" :stroke-width="1.8" />
                </button>
              </div>

              <!-- ~ 编辑资料 -->
              <!-- * 说明：提交昵称、手机与官方默认头像草稿变化字段，永不通过 SetSelfInfo 提交邮箱 -->
              <!-- * 交互：点击顶部大头像支持本地 1:1 裁剪即时上传；点击官方默认头像即时预览，保存资料时统一提交 -->
              <!-- * 依赖：profileDraft、profileAvatarDraft、defaultAvatars、verifiedEmail、updateSelfInfo -->
              <!-- * 边界：绑定后邮箱无编辑、清空、解绑或换绑控件；旧服拉取默认头像失败时静默隐藏选盘 -->
              <form v-else-if="mode === 'editProfile'" class="account-form account-profile-form" @submit.prevent="saveProfile">
                <!-- ~ 头像更换：点击头像选图后进入 1:1 裁剪弹窗确认上传；下方无框选盘提供 8 枚官方预设实时预览 -->
                <div class="account-avatar-editor" :class="{'has-default-picker': defaultAvatars.length > 0 || isLoadingDefaultAvatars}">
                  <button type="button" class="account-avatar account-avatar-edit" :class="{'is-loading': avatarLoading}" aria-label="选择图片裁剪并上传头像" title="点击选择并裁剪头像" :aria-busy="isPickingAvatar || isUploadingAvatar || avatarLoading" :disabled="isSubmitting || isPickingAvatar || isUploadingAvatar" @click="changeAvatar">
                    <span class="account-avatar-media">
                      <Transition name="account-avatar-swap" mode="out-in">
                        <img
                          v-if="!isAvatarInitialLoading"
                          :key="renderedAvatarUrl"
                          :src="renderedAvatarUrl"
                          :class="{'is-switching': isAvatarSwitching}"
                          alt=""
                          referrerpolicy="no-referrer"
                          @error="handleAvatarRenderError"
                        />
                      </Transition>
                      <span v-if="avatarLoading" class="account-avatar-loader" :class="{'is-overlay': isAvatarSwitching}" aria-hidden="true">
                        <svg class="account-avatar-spinner is-large" viewBox="0 0 24 24" fill="none">
                          <circle class="account-avatar-spinner-track" cx="12" cy="12" r="9.5" />
                          <path class="account-avatar-spinner-arc" d="M 12 2.5 A 9.5 9.5 0 0 1 21.5 12" />
                        </svg>
                      </span>
                    </span>
                    <span class="account-avatar-edit-hint" aria-hidden="true"><Camera :size="12" /></span>
                  </button>
                  <div class="account-avatar-editor-copy">
                    <div class="account-avatar-editor-title">
                      <strong>{{ selectedEditDefaultAvatar?.name || '自定义头像' }}</strong>
                      <span v-if="hasUnsavedAvatarDraft" class="account-avatar-draft-state">待保存</span>
                      <span v-else-if="isAvatarReviewPending" class="account-avatar-review-pill">
                        <Clock3 :size="11" :stroke-width="2" aria-hidden="true" />
                        <span>{{ avatarReviewBadgeText }}</span>
                      </span>
                    </div>
                    <p aria-live="polite" :role="avatarUploadError ? 'alert' : undefined">
                      {{
                        isUploadingAvatar
                          ? '正在上传，成功后自动保存；可以关闭窗口。'
                          : avatarUploadError
                            || (avatarFailed
                              ? '头像加载失败，可点击头像重新上传或选用下方预设。'
                              : hasUnsavedAvatarDraft
                                ? '预览已更新，点击底部保存资料后生效。'
                                : isAvatarReviewPending
                                  ? '当前仍展示原生效头像，点击头像可重新裁剪或切换下方预设。'
                                  : defaultAvatars.length > 0 || isLoadingDefaultAvatars
                                    ? '点击头像可裁剪上传自定义图片，或在下方切换预设。'
                                    : '点击头像选图并支持 1:1 裁剪，确认后自动保存。')
                      }}
                    </p>
                  </div>
                </div>

                <!-- ~ 编辑资料态头像审核反馈：待审展示轻量缩略图条，未通过展示驳回原因与修正建议 -->
                <div v-if="isAvatarReviewPending" class="account-avatar-pending-strip" role="status">
                  <img
                    v-if="pendingAvatarPreviewUrl"
                    :src="pendingAvatarPreviewUrl"
                    class="account-pending-thumb"
                    alt="待审核的新头像缩略图"
                  />
                  <div class="account-pending-copy">
                    <strong>{{ avatarReviewBadgeText }}</strong>
                    <span>通过后自动更新，结果同步至消息中心</span>
                  </div>
                </div>

                <ModerationGuidanceCard
                  v-else-if="isAvatarReviewRejected && avatarReview"
                  :tone="avatarReview.rejectKind === 'quality' ? 'revision' : 'violation'"
                  title="上次提交的自定义头像未通过审核"
                  :reason="avatarReview.reason || '请重新裁剪上传合规清晰的头像图片，或直接选用下方官方预设头像。'"
                  :suggestions="avatarReview.suggestions"
                  :issue-tags="avatarReview.issueTags"
                  compact
                  role="status"
                />

                <!-- ~ 官方默认头像快速切换：仅更新本地预览草稿，点击保存资料时统一提交 -->
                <DefaultAvatarPicker
                  v-if="defaultAvatars.length > 0 || isLoadingDefaultAvatars"
                  v-model="profileAvatarDraft"
                  :items="defaultAvatars"
                  :loading="isLoadingDefaultAvatars"
                  :reset-key="avatarPickerResetKey"
                  variant="edit"
                  :saved-url="user?.headerImg ?? ''"
                  :disabled="isSubmitting || isUploadingAvatar"
                />
                <label class="account-field">
                  <span>昵称</span>
                  <span class="account-input-wrap" :class="{'is-invalid': Boolean(profileModerationFeedback)}">
                    <UserRound :size="16" :stroke-width="1.8" />
                    <input ref="firstField" v-model="profileDraft.nickName" type="text" autocomplete="nickname" maxlength="32" placeholder="1 至 32 个字符" />
                  </span>
                </label>

                <ModerationGuidanceCard
                  v-if="profileModerationFeedback"
                  tone="violation"
                  title="昵称未通过校验"
                  :reason="profileModerationFeedback.reason"
                  :suggestions="profileModerationFeedback.suggestions"
                  compact
                  role="alert"
                />
                <div class="account-field">
                  <span class="account-field-head">
                    <span>验证邮箱</span>
                    <span v-if="verifiedEmail" class="account-verified-badge">已验证</span>
                    <span v-else class="account-unbound-badge">未绑定</span>
                  </span>
                  <div class="account-input-wrap is-readonly">
                    <ShieldCheck v-if="verifiedEmail" :size="16" :stroke-width="1.8" class="account-verified-icon" aria-hidden="true" />
                    <Mail v-else :size="16" :stroke-width="1.8" aria-hidden="true" />
                    <span
                      class="account-readonly-value"
                      :class="{'is-muted': !verifiedEmail}"
                      :title="verifiedEmail || (legacyUnverifiedEmail ? `${legacyUnverifiedEmail}（未验证）` : '尚未绑定验证邮箱')"
                    >
                      {{ verifiedEmail || (legacyUnverifiedEmail ? `${legacyUnverifiedEmail}（未验证）` : '尚未绑定验证邮箱') }}
                    </span>
                    <button
                      v-if="!verifiedEmail"
                      type="button"
                      class="account-inline-action"
                      :disabled="isSubmitting || isUploadingAvatar"
                      @click="startBindEmail('editProfile')"
                    >
                      去绑定
                    </button>
                  </div>
                  <span class="account-field-note">
                    {{ verifiedEmail ? '验证邮箱绑定后不可修改或解绑。' : '未验证邮箱不可用于找回密码，请通过验证码完成首次绑定。' }}
                  </span>
                </div>
                <label class="account-field">
                  <span>手机</span>
                  <span class="account-input-wrap">
                    <Phone :size="16" :stroke-width="1.8" />
                    <input v-model="profileDraft.phone" type="tel" autocomplete="tel" placeholder="可选" />
                  </span>
                </label>
                <div class="account-form-meta"><span>昵称必填，手机留空可清除；邮箱仅支持首次验证绑定。</span></div>
                <div class="account-form-actions">
                  <button type="button" class="account-secondary" :disabled="isSubmitting" @click="backToProfile">返回</button>
                  <button type="submit" class="account-submit" :disabled="isSubmitting || isUploadingAvatar">
                    <span>保存资料</span>
                    <ArrowRight :size="17" :stroke-width="1.8" />
                  </button>
                </div>
              </form>

              <!-- ~ 首次绑定邮箱 -->
              <!-- * 说明：为已登录且尚未绑定验证邮箱的老账号发送 6 位数字验证码并完成首次绑定 -->
              <!-- * 交互：若账号存在历史未验证 email 则自动预填提示，可直接发送验证码或更换地址 -->
              <!-- * 依赖：sendBindEmailCode、bindAccountEmail、activeEmailCooldownSeconds -->
              <!-- * 边界：不展示图形验证码；绑定成功后自动同步全局账号资料并返回来源视图 -->
              <form v-else-if="mode === 'bindEmail'" class="account-form" @submit.prevent="submit">
                <label class="account-field">
                  <span>绑定邮箱</span>
                  <span class="account-input-wrap">
                    <Mail :size="16" :stroke-width="1.8" />
                    <input
                      ref="firstField"
                      v-model="emailInput"
                      type="email"
                      autocomplete="email"
                      maxlength="254"
                      placeholder="输入要绑定的邮箱地址"
                    />
                  </span>
                  <span v-if="emailPrefilledFromLegacy" class="account-field-note">
                    已带入历史资料邮箱作为提示，可直接验证或修改后绑定。
                  </span>
                </label>

                <div class="account-code-row">
                  <label class="account-field account-code-field">
                    <span>邮箱验证码</span>
                    <span class="account-input-wrap">
                      <KeyRound :size="15" :stroke-width="1.8" />
                      <input
                        v-model="emailCode"
                        type="text"
                        inputmode="numeric"
                        autocomplete="one-time-code"
                        maxlength="6"
                        class="account-code-input"
                        placeholder="6 位数字验证码"
                      />
                    </span>
                  </label>
                  <button
                    type="button"
                    class="account-code-send"
                    :disabled="isSendingEmailCode || isSubmitting || activeEmailCooldownSeconds > 0"
                    @click="requestEmailVerificationCode"
                  >
                    {{ isSendingEmailCode ? '发送中…' : activeEmailCooldownSeconds > 0 ? `${activeEmailCooldownSeconds}s` : '发送验证码' }}
                  </button>
                </div>

                <div v-if="emailCodeSentHint" class="account-sent-hint" role="status">
                  {{ emailCodeSentHint }}
                </div>

                <div class="account-form-meta">
                  <span>验证码 10 分钟内有效，绑定后不可解绑或换绑。</span>
                </div>

                <div class="account-form-actions">
                  <button type="button" class="account-secondary" :disabled="isSubmitting" @click="leaveBindEmail">返回</button>
                  <button type="submit" class="account-submit" :disabled="isSubmitting || isSendingEmailCode">
                    <span>确认绑定</span>
                    <ArrowRight :size="17" :stroke-width="1.8" />
                  </button>
                </div>
              </form>

              <!-- ~ 匿名重置密码 -->
              <!-- * 说明：通过已验证邮箱 + 图形验证码发码 + 6 位邮箱验证码设置新密码，无需原密码或登录态 -->
              <!-- * 交互：发码强制校验图形验证码，发码后展示不泄露账号存在性的通用提示 -->
              <!-- * 依赖：sendEmailCode(purpose=reset)、resetAccountPassword、refreshCaptcha -->
              <!-- * 边界：重置成功后清空敏感草稿并返回登录视图，由用户使用用户名或邮箱与新密码重新登录 -->
              <form v-else-if="mode === 'resetPassword'" class="account-form is-dense" @submit.prevent="submit">
                <label class="account-field">
                  <span>已验证邮箱</span>
                  <span class="account-input-wrap">
                    <Mail :size="16" :stroke-width="1.8" />
                    <input
                      ref="firstField"
                      v-model="emailInput"
                      type="email"
                      autocomplete="email"
                      maxlength="254"
                      placeholder="输入账号已验证的邮箱"
                    />
                  </span>
                </label>

                <div class="account-captcha-row">
                  <label class="account-field account-captcha-field">
                    <span>图形验证码</span>
                    <span class="account-input-wrap">
                      <input v-model="captchaValue" type="text" inputmode="numeric" autocomplete="off" :maxlength="captchaInfo?.captchaLength || 6" placeholder="用于发送邮箱验证码" />
                    </span>
                  </label>
                  <button type="button" class="account-captcha-image" :disabled="isRefreshingCaptcha" title="点击刷新验证码" @click="refreshCaptcha">
                    <img v-if="captchaInfo?.picPath" :src="captchaInfo.picPath" alt="验证码，点击刷新" />
                    <RefreshCw v-else :size="18" :class="{'is-spinning': isRefreshingCaptcha}" />
                  </button>
                </div>

                <div class="account-code-row">
                  <label class="account-field account-code-field">
                    <span>邮箱验证码</span>
                    <span class="account-input-wrap">
                      <KeyRound :size="15" :stroke-width="1.8" />
                      <input
                        v-model="emailCode"
                        type="text"
                        inputmode="numeric"
                        autocomplete="one-time-code"
                        maxlength="6"
                        class="account-code-input"
                        placeholder="6 位数字验证码"
                      />
                    </span>
                  </label>
                  <button
                    type="button"
                    class="account-code-send"
                    :disabled="isSendingEmailCode || isSubmitting || isRefreshingCaptcha || activeEmailCooldownSeconds > 0"
                    @click="requestEmailVerificationCode"
                  >
                    {{ isSendingEmailCode ? '发送中…' : activeEmailCooldownSeconds > 0 ? `${activeEmailCooldownSeconds}s` : '发送验证码' }}
                  </button>
                </div>

                <div v-if="emailCodeSentHint" class="account-sent-hint" role="status">
                  {{ emailCodeSentHint }}
                </div>

                <label class="account-field">
                  <span>新密码</span>
                  <span class="account-input-wrap">
                    <LockKeyhole :size="16" :stroke-width="1.8" />
                    <input v-model="newPassword" :type="showPassword ? 'text' : 'password'" autocomplete="new-password" placeholder="至少 8 位，含两类字符" />
                    <button type="button" class="account-input-action" :aria-label="showPassword ? '隐藏密码' : '显示密码'" @click="showPassword = !showPassword">
                      <EyeOff v-if="showPassword" :size="16" :stroke-width="1.8" />
                      <Eye v-else :size="16" :stroke-width="1.8" />
                    </button>
                  </span>
                </label>

                <label class="account-field">
                  <span>确认新密码</span>
                  <span class="account-input-wrap">
                    <LockKeyhole :size="16" :stroke-width="1.8" />
                    <input v-model="confirmPassword" type="password" autocomplete="new-password" placeholder="再次输入新密码" />
                  </span>
                </label>

                <div class="account-form-meta">
                  <span>重置后请使用用户名或邮箱和新密码重新登录。</span>
                </div>

                <div class="account-form-actions">
                  <button type="button" class="account-secondary" :disabled="isSubmitting" @click="backToLogin">返回登录</button>
                  <button type="submit" class="account-submit" :disabled="isSubmitting || isSendingEmailCode">
                    <span>重置密码</span>
                    <ArrowRight :size="17" :stroke-width="1.8" />
                  </button>
                </div>
              </form>

              <!-- ~ 登录 / 邮箱验证注册 / 原密码修改密码 -->
              <!-- * 说明：登录支持用户名或已绑定邮箱单框自动识别，沿用按需图形验证码并提供忘记密码入口；注册要求图形验证码发邮箱码后提交注册；改密沿用旧密码流程 -->
              <!-- * 依赖：loginAccount、sendEmailCode(purpose=register)、registerAccount、changeAccountPassword -->
              <!-- * 边界：登录输入含 @ 时先做本地邮箱校验与归一化；注册提交只发送 email 与 emailCode，不再提交图形验证码 -->
              <form v-else class="account-form" :class="{'is-dense': isDenseAuthForm}" @submit.prevent="submit">
                <!-- ~ 注册默认头像预选：拉取期显示同高度 8 格圆形 loading 占位，成功后自动随机预选 1 张，旧服或断网时静默隐藏 -->
                <DefaultAvatarPicker
                  v-if="mode === 'register' && (defaultAvatars.length > 0 || isLoadingDefaultAvatars)"
                  v-model="registerAvatarUrl"
                  :items="defaultAvatars"
                  :loading="isLoadingDefaultAvatars"
                  :reset-key="avatarPickerResetKey"
                  variant="register"
                  :disabled="isSubmitting"
                />

                <label v-if="mode === 'login'" class="account-field">
                  <span>用户名 / 邮箱</span>
                  <span class="account-input-wrap">
                    <span class="account-input-prefix" :class="{'is-email': isLoginEmailInput}" aria-hidden="true">
                      <UserRound class="account-input-prefix-icon is-user" :size="16" :stroke-width="1.8" />
                      <Mail class="account-input-prefix-icon is-mail" :size="16" :stroke-width="1.8" />
                    </span>
                    <input
                      ref="firstField"
                      v-model="username"
                      type="text"
                      autocomplete="username"
                      maxlength="254"
                      placeholder="请输入用户名或已绑定邮箱"
                    />
                  </span>
                </label>

                <label v-else-if="mode === 'register'" class="account-field">
                  <span>用户名</span>
                  <span class="account-input-wrap" :class="{'is-invalid': Boolean(registerModerationFeedback)}">
                    <UserRound :size="16" :stroke-width="1.8" />
                    <input
                      ref="firstField"
                      v-model="username"
                      type="text"
                      autocomplete="username"
                      maxlength="32"
                      placeholder="4 至 32 位字母、数字或下划线"
                    />
                  </span>
                </label>

                <ModerationGuidanceCard
                  v-if="mode === 'register' && registerModerationFeedback"
                  tone="violation"
                  title="用户名未通过校验"
                  :reason="registerModerationFeedback.reason"
                  :suggestions="registerModerationFeedback.suggestions"
                  compact
                  role="alert"
                />

                <label v-if="mode === 'register'" class="account-field">
                  <span>邮箱</span>
                  <span class="account-input-wrap">
                    <Mail :size="16" :stroke-width="1.8" />
                    <input v-model="emailInput" type="email" autocomplete="email" maxlength="254" placeholder="用于验证账号与找回密码" />
                  </span>
                </label>

                <div v-if="mode === 'register' && requiresCaptcha" class="account-captcha-row">
                  <label class="account-field account-captcha-field">
                    <span>图形验证码</span>
                    <span class="account-input-wrap">
                      <input v-model="captchaValue" type="text" inputmode="numeric" autocomplete="off" :maxlength="captchaInfo?.captchaLength || 6" placeholder="用于发送邮箱验证码" />
                    </span>
                  </label>
                  <button type="button" class="account-captcha-image" :disabled="isRefreshingCaptcha" title="点击刷新验证码" @click="refreshCaptcha">
                    <img v-if="captchaInfo?.picPath" :src="captchaInfo.picPath" alt="验证码，点击刷新" />
                    <RefreshCw v-else :size="18" :class="{'is-spinning': isRefreshingCaptcha}" />
                  </button>
                </div>

                <div v-if="mode === 'register'" class="account-code-row">
                  <label class="account-field account-code-field">
                    <span>邮箱验证码</span>
                    <span class="account-input-wrap">
                      <KeyRound :size="15" :stroke-width="1.8" />
                      <input
                        v-model="emailCode"
                        type="text"
                        inputmode="numeric"
                        autocomplete="one-time-code"
                        maxlength="6"
                        class="account-code-input"
                        placeholder="6 位数字验证码"
                      />
                    </span>
                  </label>
                  <button
                    type="button"
                    class="account-code-send"
                    :disabled="isSendingEmailCode || isSubmitting || isRefreshingCaptcha || activeEmailCooldownSeconds > 0"
                    @click="requestEmailVerificationCode"
                  >
                    {{ isSendingEmailCode ? '发送中…' : activeEmailCooldownSeconds > 0 ? `${activeEmailCooldownSeconds}s` : '发送验证码' }}
                  </button>
                </div>

                <div v-if="mode === 'register' && emailCodeSentHint" class="account-sent-hint" role="status">
                  {{ emailCodeSentHint }}
                </div>

                <label class="account-field">
                  <span class="account-field-head">
                    <span>{{ mode === 'changePassword' ? '当前密码' : '密码' }}</span>
                    <button v-if="mode === 'login'" type="button" class="account-forgot-button" @click="startResetPassword">
                      忘记密码？
                    </button>
                  </span>
                  <span class="account-input-wrap">
                    <LockKeyhole :size="16" :stroke-width="1.8" />
                    <input v-model="password" :type="showPassword ? 'text' : 'password'" :autocomplete="mode === 'register' ? 'new-password' : 'current-password'" :placeholder="mode === 'changePassword' ? '请输入当前密码' : '请输入密码'" />
                    <button type="button" class="account-input-action" :aria-label="showPassword ? '隐藏密码' : '显示密码'" @click="showPassword = !showPassword">
                      <EyeOff v-if="showPassword" :size="16" :stroke-width="1.8" />
                      <Eye v-else :size="16" :stroke-width="1.8" />
                    </button>
                  </span>
                </label>

                <label v-if="mode === 'changePassword'" class="account-field">
                  <span>新密码</span>
                  <span class="account-input-wrap">
                    <LockKeyhole :size="16" :stroke-width="1.8" />
                    <input v-model="newPassword" type="password" autocomplete="new-password" placeholder="请输入新密码" />
                  </span>
                </label>

                <label v-if="mode === 'register' || mode === 'changePassword'" class="account-field">
                  <span>{{ mode === 'register' ? '确认密码' : '确认新密码' }}</span>
                  <span class="account-input-wrap">
                    <LockKeyhole :size="16" :stroke-width="1.8" />
                    <input v-model="confirmPassword" type="password" autocomplete="new-password" placeholder="再次输入密码" />
                  </span>
                </label>

                <div v-if="mode === 'login' && requiresCaptcha" class="account-captcha-row">
                  <label class="account-field account-captcha-field">
                    <span>验证码</span>
                    <span class="account-input-wrap">
                      <input v-model="captchaValue" type="text" inputmode="numeric" autocomplete="off" :maxlength="captchaInfo?.captchaLength || 6" placeholder="输入验证码" />
                    </span>
                  </label>
                  <button type="button" class="account-captcha-image" :disabled="isRefreshingCaptcha" title="点击刷新验证码" @click="refreshCaptcha">
                    <img v-if="captchaInfo?.picPath" :src="captchaInfo.picPath" alt="验证码，点击刷新" />
                    <RefreshCw v-else :size="18" :class="{'is-spinning': isRefreshingCaptcha}" />
                  </button>
                </div>

                <div class="account-form-meta">
                  <span v-if="mode === 'register'">发码需填图形验证码，注册后需手动登录</span>
                  <span v-else-if="mode === 'login' && captchaInfo && !captchaInfo.openCaptcha">登录暂不要求验证码</span>
                  <span v-else-if="mode === 'login'">验证码仅可使用一次</span>
                  <span v-else>密码至少 8 位且包含两类字符</span>
                </div>

                <div :class="{'account-form-actions': mode === 'changePassword' && canLeavePasswordChange}">
                  <button v-if="mode === 'changePassword' && canLeavePasswordChange" type="button" class="account-secondary" :disabled="isSubmitting" @click="backToProfile">返回</button>
                  <button type="submit" class="account-submit" :disabled="isSubmitting || isSendingEmailCode || (mode === 'login' && requiresCaptcha && isRefreshingCaptcha)">
                    <span>{{ mode === 'login' ? '登录工程台' : mode === 'register' ? '创建工程师账号' : '修改密码并继续' }}</span>
                    <ArrowRight :size="17" :stroke-width="1.8" />
                  </button>
                </div>
              </form>

              <div v-if="!isShowingProfile && (mode === 'login' || mode === 'register')" class="account-switch">
                <span>{{ mode === 'login' ? '还没有账号？' : '已经有账号？' }}</span>
                <button type="button" class="account-switch-button" @click="toggleMode">
                  {{ mode === 'login' ? '立即注册' : '返回登录' }}
                </button>
              </div>
            </div>
          </Transition>
        </div>
        </div>
        </Transition>
      </section>
    </div>
  </Transition>
  </Teleport>

  <AvatarCropperModal
    v-model:show="avatarCropperOpen"
    :z-index="2600"
    :file="pendingAvatarFile"
    :picking="isPickingAvatar"
    :uploading="isUploadingAvatar"
    @reselect="changeAvatar"
    @confirm="uploadCroppedAvatar"
  />
</template>

<style scoped lang="scss">
@use './account-modal';
</style>
