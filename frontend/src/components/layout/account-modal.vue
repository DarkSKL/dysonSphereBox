<script setup lang="ts">
import {ArrowRight, Camera, Eye, EyeOff, LockKeyhole, LogOut, Mail, PencilLine, Phone, RefreshCw, UserRound, X} from '@lucide/vue'
import {computed, nextTick, onBeforeUnmount, reactive, ref, watch} from 'vue'
import {useMessage} from 'naive-ui'
import AvatarCropperModal from '../common/avatar-cropper-modal.vue'
import {
  accountAutoLoginInProgress,
  accountIsAuthenticated,
  accountIsSyncing,
  accountLastError,
  accountNeedsPasswordChange,
  accountSessionReady,
  accountSessionStatus,
  accountUser,
  accountAvatarUploading,
  bootstrapAccountSession,
  changeAccountPassword,
  defaultAvatarUrl,
  fetchCaptcha,
  loginAccount,
  logoutAccount,
  refreshAccountSession,
  registerAccount,
  resolveAvatarUrl,
  updateSelfInfo,
  uploadAccountAvatar,
  type CaptchaInfo,
} from '../../pages/services/account'
import {loadServerAddress, serverAddressReady, serverEffectiveAddress} from '../../pages/services/server'

interface AccountModalProps {
  readonly open: boolean
}

const props = defineProps<AccountModalProps>()
const emit = defineEmits<{close: []}>()
const message = useMessage()
const mode = ref<'login' | 'register' | 'changePassword' | 'editProfile'>('login')
const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const newPassword = ref('')
const captchaValue = ref('')
const captchaInfo = ref<CaptchaInfo | null>(null)
const isSubmitting = ref(false)
const isRefreshingCaptcha = ref(false)
const showPassword = ref(false)
const firstField = ref<HTMLInputElement | null>(null)
const requiresCaptcha = computed(() => mode.value === 'register' || (mode.value === 'login' && (!captchaInfo.value || captchaInfo.value.openCaptcha)))
const isAuthenticated = accountIsAuthenticated
// 已登录时 login/register 均视为账号信息视图；改密与编辑资料是从账号信息进入的子视图
const isShowingProfile = computed(() => isAuthenticated.value && (mode.value === 'login' || mode.value === 'register'))
const user = accountUser
const formTransitionName = computed(() => mode.value === 'login' ? 'account-form-backward' : 'account-form-forward')
const viewTransitionName = computed(() => mode.value === 'editProfile' ? 'account-edit-open' : 'account-edit-return')
const titleId = computed(() => isShowingProfile.value ? 'account-profile-title' : mode.value === 'login' ? 'account-login-title' : mode.value === 'register' ? 'account-register-title' : mode.value === 'changePassword' ? 'account-password-title' : 'account-edit-title')
const displayName = computed(() => user.value?.nickName || user.value?.userName || '')
// 自愿改密可返回账号信息；登录后被要求强制改密时不提供返回入口
const canLeavePasswordChange = computed(() => isAuthenticated.value && !accountNeedsPasswordChange.value)
// 改密校验“不含用户名”时，恢复会话后登录输入框为空，改用当前用户的登录名
const passwordAccountName = computed(() => username.value.trim() || user.value?.userName || '')

// =============== 账号资料 ===============
// 说明：资料草稿只在进入编辑时从当前用户复制；头像加载失败回退为图标，头像地址变化后重新尝试。
const profileKeys = ['nickName', 'email', 'phone'] as const
type ProfileKey = typeof profileKeys[number]
const profileDraft = reactive<Record<ProfileKey, string>>({nickName: '', email: '', phone: ''})
const avatarFileField = ref<HTMLInputElement | null>(null)
const avatarUploadError = ref('')
const avatarCropperOpen = ref(false)
const pendingAvatarFile = ref<File | null>(null)
const acceptedAvatarTypes = ['image/jpeg', 'image/png', 'image/webp', 'image/gif', 'image/bmp']
const isUploadingAvatar = accountAvatarUploading
const avatarFailed = ref(false)
const isLoadingUser = ref(false)
const needsUserRefresh = ref(false)
// 相对头像路径属于账号服务器，不能落到 Wails 本地资源根；地址加载前暂用图标，不发送 token。
const avatarSource = computed(() => (
  resolveAvatarUrl(user.value?.headerImg, serverEffectiveAddress.value, serverAddressReady.value)
))
watch(avatarSource, () => { avatarFailed.value = false })
// 会话在编辑资料、改密或打开窗口期间失效（401、切换服务器），平稳回到登录表单并补拉验证码
watch(isAuthenticated, (authenticated) => {
  if (!authenticated) {
    avatarUploadError.value = ''
    avatarCropperOpen.value = false
    pendingAvatarFile.value = null
  }
  if (!authenticated && (mode.value === 'editProfile' || mode.value === 'changePassword')) {
    mode.value = 'login'
    password.value = ''
    newPassword.value = ''
    confirmPassword.value = ''
    if (props.open) void refreshCaptcha()
    return
  }
  if (!authenticated && props.open && !captchaInfo.value && !isRefreshingCaptcha.value && accountSessionReady.value) {
    void refreshCaptcha()
  }
})
// 启动引导完成且确认未登录时，若账号弹窗正打开且尚无验证码，立刻补拉一次验证码。
watch(accountSessionReady, (ready) => {
  if (ready && props.open && !isAuthenticated.value && mode.value !== 'changePassword' && !captchaInfo.value && !isRefreshingCaptcha.value) {
    void refreshCaptcha()
  }
})
// 受保护接口返回 409/10001 时立即切到改密视图，恢复会话和资料编辑共用此入口。
watch(accountNeedsPasswordChange, (required) => {
  if (required && isAuthenticated.value) mode.value = 'changePassword'
})
// 品牌区换位动画：切到注册时向左移出、从右侧移入；回到登录时向右移出、从左侧移入。
// 为空表示不播放，弹窗每次打开时重置，避免挂载时重放上一次的换位动画。
const artMotion = ref<'to-login' | 'to-register' | null>(null)
// =============== 电路生长 ===============
// 说明：品牌区固定若干条纵向分带，每条分带同一时间只有一条随机走线；走线按“生长 → 脉冲 → 淡出”
//       播放一个周期，周期结束（animationend）后在同一分带内重新随机生成，不重复固定轨道。
// 边界：时间轴百分比由样式中的 account-circuit-* 关键帧定义，这里只提供周期时长与起始延迟。
interface CircuitTrace {
  readonly id: number
  readonly slot: number
  readonly d: string
  readonly end: readonly [number, number]
  readonly cycle: number
  readonly delay: number
}

const CIRCUIT_SLOT_COUNT = 5
const CIRCUIT_AREA = {top: 70, bottom: 500, startX: -10, maxX: 250}
const circuitRandom = (min: number, max: number): number => min + Math.random() * (max - min)
let circuitSerial = 0

// 生成一条从左侧出发的折线：水平段为主，穿插垂直段与 45° 斜段，终点限制在 maxX 内。
const createCircuitTrace = (slot: number, delay: number): CircuitTrace => {
  const bandHeight = (CIRCUIT_AREA.bottom - CIRCUIT_AREA.top) / CIRCUIT_SLOT_COUNT
  const bandTop = CIRCUIT_AREA.top + slot * bandHeight
  const bandBottom = bandTop + bandHeight
  const points: Array<[number, number]> = [[CIRCUIT_AREA.startX, circuitRandom(bandTop + 8, bandBottom - 8)]]
  const segmentCount = 4 + Math.floor(Math.random() * 3)
  let length = 0
  for (let index = 0; index < segmentCount; index += 1) {
    const [x, y] = points[points.length - 1]
    if (x >= CIRCUIT_AREA.maxX - 12) break
    // 偶数段水平前进；奇数段随机选垂直或 45° 斜段，方向朝分带内较空的一侧
    let nextX = x
    let nextY = y
    if (index % 2 === 0) {
      nextX = Math.min(CIRCUIT_AREA.maxX, x + circuitRandom(36, 96))
    } else {
      const span = circuitRandom(14, 44)
      const direction = Math.random() < (bandBottom - y) / (bandBottom - bandTop) ? 1 : -1
      nextY = Math.min(bandBottom + 12, Math.max(bandTop - 12, y + direction * span))
      if (Math.random() < 0.4) nextX = Math.min(CIRCUIT_AREA.maxX, x + Math.abs(nextY - y))
    }
    if (nextX === x && nextY === y) continue
    length += Math.hypot(nextX - x, nextY - y)
    points.push([nextX, nextY])
  }
  const end = points[points.length - 1]
  circuitSerial += 1
  return {
    id: circuitSerial,
    slot,
    d: points.map(([x, y], index) => `${index === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${y.toFixed(1)}`).join(' '),
    end: [end[0], end[1]],
    // 周期随走线长度增长，使长短走线的生长速度接近
    cycle: 6 + length / 70 + circuitRandom(0, 1.5),
    delay,
  }
}

// 初始走线用负延迟错开相位，弹窗打开时各分带不会同时从零开始生长
const seedCircuitTraces = (): CircuitTrace[] => (
  Array.from({length: CIRCUIT_SLOT_COUNT}, (_, slot) => {
    const trace = createCircuitTrace(slot, 0)
    return {...trace, delay: circuitRandom(-trace.cycle * 0.75, 0.6)}
  })
)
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
  next[trace.slot] = createCircuitTrace(trace.slot, circuitRandom(0.3, 2.2))
  circuitTraces.value = next
}

// =============== 弹窗生命周期 ===============
// 说明：管理 Escape 关闭、验证码加载、首个输入框聚焦和页面滚动锁定。
const handleKeydown = (event: KeyboardEvent): void => {
  if (props.open && event.key === 'Escape' && !avatarCropperOpen.value) {
    emit('close')
  }
}

watch(
  () => props.open,
  async (open) => {
    document.body.classList.toggle('account-modal-open', open)
    if (!open && !isUploadingAvatar.value) {
      avatarCropperOpen.value = false
      pendingAvatarFile.value = null
    }
    if (open) {
      // 启动引导可能因后端尚未初始化而超时；打开账号入口时重新启动一次，随后由会话状态决定展示登录或资料。
      if (!accountSessionReady.value) void bootstrapAccountSession()
      void loadServerAddress().catch(() => { avatarFailed.value = true })
      artMotion.value = null
      circuitTraces.value = seedCircuitTraces()
      if (accountNeedsPasswordChange.value) mode.value = 'changePassword'
      // 重新打开时从账号信息开始，强制改密状态除外
      if (canLeavePasswordChange.value && (mode.value === 'editProfile' || mode.value === 'changePassword')) {
        mode.value = 'login'
      }
      // 仅在确认未处于初始化/自动登录验证期时才立即拉验证码，避免尚未判定是否有持久化 token 时多余请求。
      const waitingInitialBootstrap = !accountSessionReady.value && (accountSessionStatus.value === 'idle' || accountSessionStatus.value === 'initializing' || accountSessionStatus.value === 'syncing')
      if (!isAuthenticated.value && mode.value !== 'changePassword' && !waitingInitialBootstrap) {
        void refreshCaptcha()
      }
      // 已持有 token 但尚未验证、资料缺失或上次同步离线时，打开账号入口即走统一刷新，不再要求用户额外点击。
      if (isAuthenticated.value && !accountIsSyncing.value && (accountSessionStatus.value !== 'authenticated' || !user.value || needsUserRefresh.value)) {
        void reloadUser()
      }
      await nextTick()
      firstField.value?.focus()
    }
  },
  {immediate: true},
)

// 品牌区只在注册模式位于右侧，其余模式（登录、改密、账号信息）位于左侧；仅跨越两侧时播放换位动画
watch(mode, (next, prev) => {
  if (next === 'editProfile' || prev === 'editProfile') {
    artMotion.value = null
    return
  }
  const wasRight = prev === 'register'
  const isRight = next === 'register'
  if (wasRight !== isRight) {
    artMotion.value = isRight ? 'to-register' : 'to-login'
  }
})

window.addEventListener('keydown', handleKeydown)
onBeforeUnmount(() => {
  document.body.classList.remove('account-modal-open')
  window.removeEventListener('keydown', handleKeydown)
})

// =============== 模式切换与验证码 ===============
// 说明：登录和注册共用用户名、密码与一次性验证码状态；切换时重新获取验证码。
const toggleMode = (): void => {
  mode.value = mode.value === 'login' ? 'register' : 'login'
  showPassword.value = false
  password.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  captchaValue.value = ''
  void refreshCaptcha()
}

async function refreshCaptcha(): Promise<void> {
  isRefreshingCaptcha.value = true
  captchaInfo.value = null
  captchaValue.value = ''
  try {
    captchaInfo.value = await fetchCaptcha()
  } catch (error) {
    message.error(`验证码加载失败：${error instanceof Error ? error.message : String(error)}`)
  } finally {
    isRefreshingCaptcha.value = false
  }
}

// =============== 表单提交 ===============
// 说明：按接口规范执行注册、登录、强制改密和退出；已提交的验证码不会重复使用。
const submit = async (): Promise<void> => {
  if (isSubmitting.value) return
  const accountName = username.value.trim()
  if (mode.value !== 'changePassword' && !accountName) {
    message.warning('请输入用户名。')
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
  if (requiresCaptcha.value && (!captchaInfo.value || !captchaValue.value.trim())) {
    message.warning('请输入验证码。')
    return
  }

  const usedCaptcha = requiresCaptcha.value
  isSubmitting.value = true
  try {
    if (mode.value === 'register') {
      await registerAccount({
        username: accountName,
        password: password.value,
        captcha: captchaValue.value.trim(),
        captchaId: captchaInfo.value!.captchaId,
      })
      message.success('注册成功，请登录。')
      mode.value = 'login'
      password.value = ''
      confirmPassword.value = ''
      await refreshCaptcha()
      return
    }

    if (mode.value === 'changePassword') {
      await changeAccountPassword(password.value, newPassword.value)
      try {
        await logoutAccount()
      } catch {
        // 密码已修改且本地会话已由 logoutAccount 清除，继续要求重新登录。
      }
      mode.value = 'login'
      password.value = ''
      newPassword.value = ''
      confirmPassword.value = ''
      message.success('密码已修改，请重新登录。')
      await refreshCaptcha()
      return
    }

    const result = await loginAccount({
      username: accountName,
      password: password.value,
      ...(usedCaptcha && captchaInfo.value
        ? {captcha: captchaValue.value.trim(), captchaId: captchaInfo.value.captchaId}
        : {}),
    })
    if (result.needChangePassword) {
      mode.value = 'changePassword'
      newPassword.value = ''
      confirmPassword.value = ''
      message.warning('此账号需要先修改密码。')
      return
    }
    // 登录响应已包含服务器确认的用户与主体；写操作完成后的本地快照同步会更新全局会话，不需要再手动拉取一次资料。
    message.success('登录成功。')
    emit('close')
  } catch (error) {
    if (accountNeedsPasswordChange.value) {
      mode.value = 'changePassword'
    } else {
      message.error(error instanceof Error ? error.message : String(error))
    }
    if (usedCaptcha) await refreshCaptcha()
  } finally {
    isSubmitting.value = false
  }
}

const isPasswordLocallyValid = (value: string, accountName: string): boolean => {
  const classes = [/[A-Za-z]/.test(value), /\d/.test(value), /[^A-Za-z0-9\s]/.test(value)]
  const commonPasswords = new Set(['password123', '12345678', 'admin123'])
  return new TextEncoder().encode(value).length <= 72
    && value.length >= 8
    && classes.filter(Boolean).length >= 2
    && !/\s/.test(value)
    && !(accountName && value.toLowerCase().includes(accountName.toLowerCase()))
    && !commonPasswords.has(value.toLowerCase())
}

// =============== 账号信息子视图 ===============
// 说明：编辑资料与自愿改密都从账号信息进入，返回时清空密码输入，不保留敏感草稿。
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
  avatarUploadError.value = ''
  avatarFailed.value = false
  mode.value = 'editProfile'
}

// 选图后先进入 1:1 裁剪弹窗确认再上传；失败保留当前已保存头像，可重新选图或重试。
const changeAvatar = (): void => {
  if (isSubmitting.value || isUploadingAvatar.value) return
  avatarFileField.value?.click()
}

const selectAvatarForCrop = (event: Event): void => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || isSubmitting.value || isUploadingAvatar.value) return
  if (!acceptedAvatarTypes.includes(file.type)) {
    message.warning('请选择 JPEG、PNG、WebP、GIF 或 BMP 格式的图片。')
    return
  }
  avatarUploadError.value = ''
  pendingAvatarFile.value = file
  avatarCropperOpen.value = true
}

const uploadCroppedAvatar = async (file: File): Promise<void> => {
  if (isSubmitting.value || isUploadingAvatar.value) return
  avatarUploadError.value = ''
  try {
    await uploadAccountAvatar(file)
    avatarFailed.value = false
    avatarCropperOpen.value = false
    pendingAvatarFile.value = null
    message.success('头像已上传并保存。')
  } catch (error) {
    avatarUploadError.value = `头像上传失败：${error instanceof Error ? error.message : String(error)} 可重新选择图片重试。`
    message.error(avatarUploadError.value)
  }
}

const startChangePassword = (): void => {
  showPassword.value = false
  password.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  mode.value = 'changePassword'
}

const backToProfile = (): void => {
  if (isSubmitting.value) return
  showPassword.value = false
  password.value = ''
  newPassword.value = ''
  confirmPassword.value = ''
  mode.value = 'login'
}

// saveProfile 只提交变化资料；永不回传头像草稿，避免回滚即时上传结果。
const saveProfile = async (): Promise<void> => {
  if (isSubmitting.value || isUploadingAvatar.value) return
  const current = user.value
  const next = Object.fromEntries(profileKeys.map((key) => [key, profileDraft[key].trim()])) as Record<ProfileKey, string>
  const nickLength = Array.from(next.nickName).length
  if (!nickLength || nickLength > 32) {
    message.warning('昵称需填写 1 至 32 个字符。')
    return
  }
  // 邮箱格式由服务端统一校验，避免客户端拒绝兼容的合法邮箱。
  if (new TextEncoder().encode(next.email).length > 254) {
    message.warning('邮箱地址不能超过 254 字节。')
    return
  }
  if (next.phone && (next.phone.length > 32 || !/^[0-9+ ()-]+$/.test(next.phone) || !/[0-9]/.test(next.phone))) {
    message.warning('请输入有效的手机号。')
    return
  }
  const changes: Partial<Record<ProfileKey, string>> = {}
  for (const key of profileKeys) {
    if (next[key] !== (current?.[key] ?? '')) changes[key] = next[key]
  }
  if (!Object.keys(changes).length) {
    message.info('资料没有变化。')
    mode.value = 'login'
    return
  }

  isSubmitting.value = true
  try {
    // updateSelfInfo 内部完成统一刷新；返回空表示资料已保存但最新用户读取失败。
    const updated = await updateSelfInfo(changes)
    needsUserRefresh.value = !updated
    if (!updated) message.warning('资料已保存，最新信息读取失败，请重新打开账号窗口重试。')
    else message.success('资料已更新。')
    mode.value = isAuthenticated.value && accountNeedsPasswordChange.value ? 'changePassword' : 'login'
  } catch (error) {
    message.error(error instanceof Error ? error.message : String(error))
  } finally {
    isSubmitting.value = false
  }
}

const signOut = async (): Promise<void> => {
  try {
    await logoutAccount()
    message.success('已退出登录。')
    mode.value = 'login'
    await refreshCaptcha()
  } catch (error) {
    message.error(error instanceof Error ? error.message : String(error))
  }
}
</script>

<template>
  <!-- ~ 账号登录注册弹窗 -->
  <!-- * 说明：登录、注册与账号概览使用品牌分栏；编辑资料使用独立表单，隐藏品牌文案与电路装饰 -->
  <!-- * 交互：点击遮罩或关闭按钮退出，点击切换入口改变模式，Enter 提交当前表单，Escape 关闭弹窗 -->
  <!-- * 依赖：依赖 open、表单状态与 useMessage -->
  <!-- * 边界：只经 Wails 账号服务调用服务器，token 不进入前端；会话失效时返回登录表单 -->
  <Transition name="account-modal">
    <div v-if="open" class="account-modal-backdrop" @pointerdown.self="emit('close')">
      <section
        class="account-modal-card"
        :class="{'is-register': mode === 'register'}"
        role="dialog"
        aria-modal="true"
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
                <h2 v-else-if="mode === 'changePassword'" id="account-password-title">修改密码</h2>
                <h2 v-else id="account-edit-title">编辑资料</h2>
                <p v-if="isShowingProfile">管理你的工程师档案与登录安全。</p>
                <p v-else-if="mode === 'login'">使用用户名登录后继续管理你的戴森球工程。</p>
                <p v-else-if="mode === 'register'">建立你的工程师档案，保存每一次跃迁。</p>
                <p v-else-if="mode === 'changePassword'">设置新密码后需要重新登录。</p>
                <p v-else>昵称会在联机大厅与房间中显示。</p>
                <!-- ~ 会话过期提示：服务器明确拒绝原 token 后展示，仅用于登录视图 -->
                <p v-if="!isShowingProfile && mode === 'login' && accountSessionStatus === 'expired'" class="account-session-expired" role="status">
                  {{ accountLastError || '登录状态已失效，请重新登录。' }}
                </p>
              </div>

              <!-- ~ 账号概览：仅保留头像、昵称与账号操作，联系方式在编辑资料中管理 -->
              <div v-if="isShowingProfile" class="account-profile">
                <div class="account-profile-card">
                  <span class="account-avatar" aria-hidden="true">
                    <img v-if="avatarSource && !avatarFailed" :src="avatarSource" alt="" @error="avatarFailed = true" />
                    <img v-else :src="defaultAvatarUrl" alt="" referrerpolicy="no-referrer" />
                  </span>
                  <div class="account-profile-identity">
                    <strong :title="displayName">{{ displayName || ((isLoadingUser || accountAutoLoginInProgress) ? '正在自动登录验证…' : '暂未连接账号服务器') }}</strong>
                    <span v-if="user?.userName">@{{ user.userName }}</span>
                    <span v-else-if="accountSessionStatus === 'offline'">{{ accountLastError || '网络恢复后将自动重连，也可手动重试。' }}</span>
                  </div>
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

              <!-- ~ 编辑资料：只提交变化字段；联系方式留空可清除，昵称必填 -->
              <form v-else-if="mode === 'editProfile'" class="account-form account-profile-form" @submit.prevent="saveProfile">
                <!-- ~ 头像更换：点击头像选图后进入 1:1 裁剪弹窗确认上传；上传中禁用重复操作，失败保留原头像并提示重试 -->
                <div class="account-avatar-editor">
                  <input ref="avatarFileField" type="file" :accept="acceptedAvatarTypes.join(',')" hidden :disabled="isSubmitting || isUploadingAvatar" @change="selectAvatarForCrop" />
                  <button type="button" class="account-avatar account-avatar-edit" aria-label="选择图片裁剪并上传头像" title="点击选择并裁剪头像" :aria-busy="isUploadingAvatar" :disabled="isSubmitting || isUploadingAvatar" @click="changeAvatar">
                    <img v-if="avatarSource && !avatarFailed" :src="avatarSource" alt="" referrerpolicy="no-referrer" @error="avatarFailed = true" />
                    <img v-else :src="defaultAvatarUrl" alt="" referrerpolicy="no-referrer" />
                    <span class="account-avatar-edit-hint"><Camera :size="13" /></span>
                  </button>
                  <div class="account-avatar-editor-copy">
                    <p aria-live="polite" :role="avatarUploadError ? 'alert' : undefined">{{ isUploadingAvatar ? '正在上传，成功后自动保存；可以关闭窗口。' : avatarUploadError || (avatarFailed ? '头像图片加载失败，可点击头像重新上传' : '点击头像选图并支持 1:1 裁剪，确认后自动保存。') }}</p>
                  </div>
                </div>
                <label class="account-field">
                  <span>昵称</span>
                  <span class="account-input-wrap">
                    <UserRound :size="16" :stroke-width="1.8" />
                    <input ref="firstField" v-model="profileDraft.nickName" type="text" autocomplete="nickname" maxlength="32" placeholder="1 至 32 个字符" />
                  </span>
                </label>
                <label class="account-field">
                  <span>邮箱</span>
                  <span class="account-input-wrap">
                    <Mail :size="16" :stroke-width="1.8" />
                    <input v-model="profileDraft.email" type="email" autocomplete="email" placeholder="可选" />
                  </span>
                </label>
                <label class="account-field">
                  <span>手机</span>
                  <span class="account-input-wrap">
                    <Phone :size="16" :stroke-width="1.8" />
                    <input v-model="profileDraft.phone" type="tel" autocomplete="tel" placeholder="可选" />
                  </span>
                </label>
                <div class="account-form-meta"><span>昵称必填，邮箱和手机留空可清除。</span></div>
                <div class="account-form-actions">
                  <button type="button" class="account-secondary" :disabled="isSubmitting" @click="backToProfile">返回</button>
                  <button type="submit" class="account-submit" :disabled="isSubmitting || isUploadingAvatar">
                    <span>保存资料</span>
                    <ArrowRight :size="17" :stroke-width="1.8" />
                  </button>
                </div>
              </form>

              <form v-else class="account-form" @submit.prevent="submit">
                <label v-if="mode !== 'changePassword'" class="account-field">
                  <span>用户名</span>
                  <span class="account-input-wrap">
                    <UserRound :size="16" :stroke-width="1.8" />
                    <input ref="firstField" v-model="username" type="text" autocomplete="username" placeholder="4 至 32 位字母、数字或下划线" />
                  </span>
                </label>

                <label class="account-field">
                  <span>{{ mode === 'changePassword' ? '当前密码' : '密码' }}</span>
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

                <div v-if="requiresCaptcha" class="account-captcha-row">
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
                  <span v-if="mode === 'register'">注册验证码始终必填</span>
                  <span v-else-if="mode === 'login' && captchaInfo && !captchaInfo.openCaptcha">登录暂不要求验证码</span>
                  <span v-else>验证码仅可使用一次</span>
                </div>

                <div :class="{'account-form-actions': mode === 'changePassword' && canLeavePasswordChange}">
                  <button v-if="mode === 'changePassword' && canLeavePasswordChange" type="button" class="account-secondary" :disabled="isSubmitting" @click="backToProfile">返回</button>
                  <button type="submit" class="account-submit" :disabled="isSubmitting || isRefreshingCaptcha">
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

  <AvatarCropperModal
    v-model:show="avatarCropperOpen"
    :file="pendingAvatarFile"
    :uploading="isUploadingAvatar"
    @reselect="pendingAvatarFile = $event"
    @confirm="uploadCroppedAvatar"
  />
</template>

<style scoped lang="scss">
:global(body.account-modal-open) {
  overflow: hidden;
}

.account-modal-backdrop {
  position: fixed;
  z-index: 100;
  inset: 0;
  display: grid;
  place-items: center;
  padding: 24px;
  background: rgb(1 4 12 / 0.62);
  backdrop-filter: blur(10px);
}

// =============== 弹窗卡片与品牌区配色 ===============
// 说明：品牌区配色随主题切换；日间沿用石墨黑无彩色基调，夜间使用深空蓝底与炫蓝脉冲。
// 布局：各模式保留卡片尺寸；编辑资料隐藏品牌区、将表单居中，窄窗口单独处理滚动。
.account-modal-card {
  --account-motion: 620ms cubic-bezier(0.65, 0, 0.35, 1);
  // 品牌区斜边的水平跨度
  --account-slant: 56px;
  --account-art-bg:
    radial-gradient(ellipse 80% 55% at 18% 12%, rgb(255 255 255 / 0.07), transparent 70%),
    linear-gradient(160deg, #2c2c2f 0%, #1c1c1e 55%, #111113 100%);
  --account-art-line: rgb(255 255 255 / 0.09);
  --account-art-pulse: rgb(245 245 245 / 0.75);
  --account-art-pulse-glow: rgb(255 255 255 / 0.35);
  --account-art-kicker: rgb(245 245 245 / 0.62);
  --account-art-text: #f5f5f5;

  position: relative;
  width: min(760px, calc(100vw - 32px));
  // 常规高度按最长的注册表单确定，所有模式共用；低窗口缩到可视区内，由表单面板承接纵向滚动。
  height: min(540px, calc(100vh - 48px));
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-radius: 8px;
  background: var(--ds-bg-panel);
  box-shadow: 0 28px 80px rgb(0 0 0 / 0.36);
  isolation: isolate;
  // 作为尺寸容器，子元素用 cqw 按卡片宽度定位
  container-type: inline-size;
}

.account-modal-view {
  position: absolute;
  inset: 0;
}

:root[data-theme='dark'] .account-modal-card {
  --account-art-bg:
    radial-gradient(ellipse 80% 55% at 18% 12%, rgb(76 194 255 / 0.14), transparent 70%),
    radial-gradient(ellipse 70% 50% at 90% 95%, rgb(122 108 255 / 0.12), transparent 70%),
    linear-gradient(160deg, #0b1a33 0%, #071225 55%, #050b17 100%);
  --account-art-line: rgb(125 212 255 / 0.13);
  --account-art-pulse: rgb(125 212 255 / 0.9);
  --account-art-pulse-glow: rgb(76 194 255 / 0.6);
  --account-art-kicker: var(--ds-brand);
  --account-art-text: #f3f6ff;
}

.account-close {
  position: absolute;
  z-index: 6;
  top: 14px;
  right: 14px;
  display: grid;
  width: 34px;
  height: 34px;
  place-items: center;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-primary);
  cursor: pointer;
  transition: color var(--account-motion), border-color var(--account-motion), background-color 160ms ease, transform 160ms ease;
}

.account-close:hover {
  border-color: var(--ds-border-strong);
  background: var(--ds-hover-bg);
  transform: rotate(4deg);
}

// 注册模式下关闭按钮位于品牌区之上，改用品牌区文字色
.is-register .account-close {
  border-color: rgb(255 255 255 / 0.16);
  color: var(--account-art-text);
}

.is-register .account-close:hover {
  border-color: rgb(255 255 255 / 0.36);
  background: rgb(255 255 255 / 0.08);
}

.account-art,
.account-form-panel {
  position: absolute;
  top: 0;
  bottom: 0;
}

.account-form-panel {
  transition: transform var(--account-motion);
}

// =============== 品牌区 ===============
// 说明：品牌区是固定形状的平行四边形（两条斜边同向），比可见槽位宽一个斜边跨度；
//       登录时左斜边伸出卡片左侧，注册时右斜边伸出卡片右侧，被卡片 overflow 裁掉。
//       切换时只做整体平移，clip-path 不变，靠近表单的斜边始终保持同一方向。
// 边界：斜边只裁掉品牌区自身，露出的三角区域为卡片底色，不侵入表单区。
.account-art {
  z-index: 2;
  left: calc(var(--account-slant) * -1);
  width: calc(42cqw + var(--account-slant));
  overflow: hidden;
  background: var(--account-art-bg);
  clip-path: polygon(var(--account-slant) 0, 100% 0, calc(100% - var(--account-slant)) 100%, 0 100%);
}

.is-register .account-art {
  transform: translateX(calc(58cqw + var(--account-slant)));
}

// 换位动画：先沿切换方向移出卡片，再从卡片另一侧移入到新槽位，不从表单区上方横穿
// 位置：-42cqw 为完全移出左侧，100cqw + 斜边跨度为完全移出右侧
.account-art.is-moving-to-register {
  animation: account-art-to-register 760ms both;
}

.account-art.is-moving-to-login {
  animation: account-art-to-login 760ms both;
}

.account-circuit {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  fill: none;
  mask-image: linear-gradient(180deg, #000 0%, #000 45%, transparent 78%);
}

// 一条走线的时间轴（占单个周期的百分比）：0–34% 生长，34–68% 脉冲沿线抵达并点亮终点，88–100% 整体淡出。
// 周期时长与起始延迟由走线元素上的 --circuit-cycle / --circuit-delay 提供，子元素共用同一时序。
// 周期只播放一次，结束后由脚本在同一分带重新生成走线。
.account-circuit-line {
  animation: account-circuit-life var(--circuit-cycle) linear var(--circuit-delay) 1 both;
}

// 底线：pathLength 归一化为 100，用 dashoffset 从起点向终点“长出”，生长完成后保持完整
.account-circuit-trace {
  stroke: var(--account-art-line);
  stroke-width: 1;
  stroke-dasharray: 100;
  stroke-dashoffset: 0;
  animation: account-circuit-grow var(--circuit-cycle) cubic-bezier(0.3, 0.1, 0.4, 1) var(--circuit-delay) 1 both;
}

// 生长尖端：沿同一路径与同一缓动前进，与底线生长前沿对齐；不支持 offset-path 时不显示
.account-circuit-tip {
  display: none;
  fill: var(--account-art-pulse);
  opacity: 0;
}

@supports (offset-path: path('M 0 0 L 1 1')) {
  .account-circuit-tip {
    display: block;
    animation:
      account-circuit-tip-move var(--circuit-cycle) cubic-bezier(0.3, 0.1, 0.4, 1) var(--circuit-delay) 1 both,
      account-circuit-tip-fade var(--circuit-cycle) linear var(--circuit-delay) 1 both;
  }
}

// 脉冲：pathLength 归一化为 100，短划在生长完成后从起点走到终点，其余时间静止，形成间歇信号。
// 行进用缓入缓出曲线（起步加速、抵达前减速落入节点），透明度独立动画让短划在两端淡入淡出，不在边缘突然出现或消失。
.account-circuit-pulse {
  stroke: var(--account-art-pulse);
  stroke-width: 1.5;
  stroke-linecap: round;
  stroke-dasharray: 14 100;
  stroke-dashoffset: 14;
  opacity: 0;
  animation-name: account-circuit-travel, account-circuit-fade;
  animation-duration: var(--circuit-cycle);
  animation-delay: var(--circuit-delay);
  animation-timing-function: cubic-bezier(0.55, 0, 0.25, 1), linear;
  animation-iteration-count: 1;
  animation-fill-mode: both;
}

.account-circuit-pulse.is-glow {
  stroke: var(--account-art-pulse-glow);
  stroke-width: 5;
  stroke-opacity: 0.5;
}

.account-circuit-node,
.account-circuit-ring {
  transform-box: fill-box;
  transform-origin: center;
  animation-duration: var(--circuit-cycle);
  animation-delay: var(--circuit-delay);
  animation-iteration-count: 1;
  animation-fill-mode: both;
}

// 节点与对应脉冲同周期：生长完成后浮现，脉冲抵达时快速点亮并轻微放大，随后缓慢回落
.account-circuit-node {
  fill: var(--account-art-pulse);
  opacity: 0.28;
  animation-name: account-circuit-node;
}

// 抵达时向外扩散一圈涟漪，强调信号落点
.account-circuit-ring {
  fill: none;
  stroke: var(--account-art-pulse);
  stroke-width: 1;
  opacity: 0;
  animation-name: account-circuit-ring;
  animation-timing-function: cubic-bezier(0.2, 0.7, 0.3, 1);
}

// 文案始终对齐卡片内的可见槽位：登录时槽位在品牌区内偏移一个斜边跨度，注册时偏移为 0
.account-art-copy {
  position: absolute;
  z-index: 1;
  bottom: 44px;
  left: 32px;
  display: grid;
  // 右侧额外让出一个斜边跨度，文案底部不会碰到斜边
  width: calc(42cqw - 64px - var(--account-slant));
  gap: 10px;
  color: var(--account-art-text);
  transform: translateX(var(--account-slant));
  // 在品牌区完全移出卡片的瞬间（换位动画 46% ≈ 350ms）切换偏移，移入时文案已在新位置
  transition: transform 0s 350ms;
}

.is-register .account-art-copy {
  transform: translateX(0);
}

.account-art-kicker {
  color: var(--account-art-kicker);
  font-family: var(--ds-font-display);
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.2em;
}

.account-art-copy strong {
  font-size: 21px;
  font-weight: 650;
  line-height: 1.4;
  letter-spacing: 0.02em;
}

// =============== 表单区 ===============
// 说明：新旧表单内容叠放在同一网格单元内交叉过渡，离场内容不占位，避免切换时跳动。
// 边界：显式约束网格轨道与子项最小宽度，避免 WebView 按输入框固有宽度撑开表单；低窗口允许纵向滚动。
.account-form-panel {
  z-index: 1;
  left: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  width: 58cqw;
  align-items: safe center;
  justify-items: center;
  padding: 26px 48px 22px;
  overflow: hidden;
  overflow-y: auto;
  transform: translateX(42cqw);
}

.is-register .account-form-panel {
  transform: translateX(0);
}

.account-form-inner {
  grid-area: 1 / 1;
  min-width: 0;
  width: 100%;
  max-width: 320px;
}

.account-form-heading h2 {
  margin: 0 0 4px;
  color: var(--ds-text-primary);
  font-size: 25px;
  font-weight: 700;
  letter-spacing: 0.01em;
  line-height: 1.15;
}

.account-form-heading p {
  margin: 0;
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.5;
}

// 会话过期提示沿用警告色，无独立背景与圆角，避免在登录表单顶部增加卡片层级。
.account-form-heading .account-session-expired {
  margin-top: 6px;
  color: var(--ds-warning);
}

.account-form {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 10px;
  margin-top: 18px;
}

.account-field {
  display: grid;
  min-width: 0;
  gap: 5px;
  color: var(--ds-text-secondary);
  font-size: 11px;
  font-weight: 650;
  line-height: 1.4;
}

.account-input-wrap {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 9px;
  height: 36px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-muted);
  transition: border-color 160ms ease, box-shadow 160ms ease;
}

.account-input-wrap:focus-within {
  border-color: var(--ds-brand);
  box-shadow: 0 0 0 3px var(--ds-brand-glow);
}

.account-input-wrap input {
  min-width: 0;
  flex: 1;
  border: 0;
  outline: 0;
  background: transparent;
  color: var(--ds-text-primary);
  font: inherit;
  font-size: 13px;
}

.account-input-wrap > svg {
  flex: 0 0 16px;
}

.account-input-wrap input::placeholder {
  color: var(--ds-text-muted);
  opacity: 0.8;
}

.account-input-action,
.account-text-button,
.account-switch-button {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
}

.account-input-action:hover,
.account-text-button:hover,
.account-switch-button:hover {
  color: var(--ds-brand);
}

.account-captcha-row {
  display: flex;
  align-items: end;
  gap: 10px;
}

.account-captcha-field {
  flex: 1 1 0;
}

.account-captcha-image {
  display: grid;
  width: 112px;
  height: 36px;
  flex: 0 0 112px;
  place-items: center;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-muted);
  cursor: pointer;
}

.account-captcha-image img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.account-captcha-image:disabled,
.account-submit:disabled {
  cursor: wait;
  opacity: 0.65;
}

// =============== 账号信息与资料编辑 ===============
// 说明：概览仅展示身份与操作；编辑模式使用单栏表单与头像草稿预览，低窗口允许滚动。
.account-profile {
  display: grid;
  gap: 14px;
  margin-top: 22px;
}

.account-profile-card {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.account-avatar {
  display: grid;
  width: 46px;
  height: 46px;
  flex: 0 0 46px;
  place-items: center;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-muted);
}

.account-avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.account-profile-identity {
  display: grid;
  min-width: 0;
  flex: 1;
  gap: 2px;
}

.account-profile-identity strong {
  overflow: hidden;
  color: var(--ds-text-primary);
  font-size: 15px;
  font-weight: 700;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-profile-identity span {
  overflow: hidden;
  color: var(--ds-text-muted);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-text-button {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font: inherit;
  font-size: 12px;
}

.account-avatar-editor {
  display: flex;
  align-items: center;
  gap: 14px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--ds-border-default);
}

.account-profile-form {
  grid-template-columns: minmax(0, 1fr);
  gap: 14px;
}

.account-profile-form > .account-field {
  min-width: 0;
  font-size: 12px;
}

.account-profile-form > .account-form-actions {
  padding-top: 14px;
  border-top: 1px solid var(--ds-border-default);
}

.account-avatar-edit {
  position: relative;
  width: 64px;
  height: 64px;
  flex-basis: 64px;
  padding: 0;
  cursor: pointer;
}

.account-avatar-edit-hint {
  position: absolute;
  right: 0;
  bottom: 0;
  display: grid;
  width: 22px;
  height: 22px;
  place-items: center;
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
}

.account-avatar-editor-copy {
  min-width: 0;
}

.account-avatar-editor button:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

.account-avatar-editor button:focus-visible {
  outline: 2px solid var(--ds-brand);
  outline-offset: 3px;
}

.account-avatar-editor-copy p {
  margin: 4px 0 0;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.5;
}

.account-profile-actions,
.account-form-actions {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.account-form-actions {
  grid-template-columns: auto 1fr;
}

// =============== 弹窗按钮 ===============
// 说明：主按钮（提交）与次按钮（返回、编辑、改密、退出）共用高度、圆角、字号与焦点环，只以填充区分层级。
// 交互：悬停变色，按下轻微下沉；禁用时降低不透明度，提交中显示等待光标。
.account-secondary,
.account-submit {
  display: flex;
  width: 100%;
  min-height: 42px;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin-top: 4px;
  padding: 0 18px;
  border: 1px solid transparent;
  border-radius: 4px;
  cursor: pointer;
  font: inherit;
  font-size: 13px;
  font-weight: 650;
  letter-spacing: 0.02em;
  white-space: nowrap;
  transition:
    background-color 160ms ease,
    border-color 160ms ease,
    color 160ms ease,
    transform 120ms ease;
}

.account-secondary:focus-visible,
.account-submit:focus-visible {
  outline: 2px solid var(--ds-focus-ring);
  outline-offset: 2px;
}

.account-secondary:active:not(:disabled),
.account-submit:active:not(:disabled) {
  transform: translateY(1px);
}

.account-secondary {
  border-color: var(--ds-border-default);
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
}

.account-secondary:hover:not(:disabled) {
  border-color: var(--ds-border-strong);
  background: var(--ds-hover-bg);
}

.account-secondary:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

// 退出登录为次按钮，悬停时以错误色提示这是离开会话的操作。
.account-signout:hover:not(:disabled) {
  border-color: var(--ds-error-border);
  background: var(--ds-error-bg);
  color: var(--ds-error);
}

.account-form-actions .account-secondary {
  width: auto;
  min-width: 88px;
}

.is-spinning {
  animation: account-spin 900ms linear infinite;
}

@keyframes account-spin {
  to { transform: rotate(360deg); }
}

.account-form-meta,
.account-switch {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.45;
}

.account-check {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  cursor: pointer;
}

.account-check input {
  accent-color: var(--ds-brand);
}

.account-terms {
  max-width: 280px;
  line-height: 1.45;
}

.account-submit {
  border-color: var(--ds-brand);
  background: var(--ds-brand);
  color: var(--ds-brand-contrast-text);
  font-weight: 700;
}

.account-submit:hover:not(:disabled) {
  border-color: var(--ds-brand-hover);
  background: var(--ds-brand-hover);
}

// 箭头图标随悬停向右轻移，提示“继续”方向。
.account-submit svg {
  transition: transform 160ms ease;
}

.account-submit:hover:not(:disabled) svg {
  transform: translateX(2px);
}

.account-switch {
  justify-content: center;
  margin-top: 14px;
}

.account-switch-button {
  color: var(--ds-brand);
  font-weight: 700;
}

// =============== 过渡动画 ===============
.account-edit-open-enter-active,
.account-edit-open-leave-active,
.account-edit-return-enter-active,
.account-edit-return-leave-active {
  pointer-events: none;
  transition: transform 260ms cubic-bezier(0.23, 1, 0.32, 1), opacity 260ms ease;
}

.account-edit-open-leave-active,
.account-edit-return-leave-active {
  transition-duration: 200ms;
}

.account-edit-open-leave-to,
.account-edit-return-enter-from {
  opacity: 0;
  transform: translateX(-24px);
}

.account-edit-open-enter-from,
.account-edit-return-leave-to {
  opacity: 0;
  transform: translateX(24px);
}

.account-modal-enter-active,
.account-modal-leave-active {
  transition: opacity 260ms ease;
}

.account-modal-enter-from,
.account-modal-leave-to {
  opacity: 0;
}

// 表单内容：旧内容先快速离场，新内容在面板平移过半后进场
.account-form-forward-leave-active,
.account-form-backward-leave-active {
  transition: opacity 220ms ease-in, transform 220ms ease-in;
}

.account-form-forward-enter-active,
.account-form-backward-enter-active {
  transition: opacity 340ms ease-out 240ms, transform 340ms cubic-bezier(0.22, 1, 0.36, 1) 240ms;
}

.account-form-forward-leave-to,
.account-form-backward-enter-from {
  opacity: 0;
  transform: translateX(-24px);
}

.account-form-forward-enter-from,
.account-form-backward-leave-to {
  opacity: 0;
  transform: translateX(24px);
}

// 前半程加速移出，后半程在卡片另一侧外瞬移后减速移入
@keyframes account-art-to-register {
  0% {
    transform: translateX(0);
    animation-timing-function: cubic-bezier(0.55, 0, 0.9, 0.45);
  }
  46% { transform: translateX(-42cqw); }
  46.01% {
    transform: translateX(calc(100cqw + var(--account-slant)));
    animation-timing-function: cubic-bezier(0.1, 0.55, 0.3, 1);
  }
  100% { transform: translateX(calc(58cqw + var(--account-slant))); }
}

@keyframes account-art-to-login {
  0% {
    transform: translateX(calc(58cqw + var(--account-slant)));
    animation-timing-function: cubic-bezier(0.55, 0, 0.9, 0.45);
  }
  46% { transform: translateX(calc(100cqw + var(--account-slant))); }
  46.01% {
    transform: translateX(-42cqw);
    animation-timing-function: cubic-bezier(0.1, 0.55, 0.3, 1);
  }
  100% { transform: translateX(0); }
}

@keyframes account-circuit-life {
  0%,
  88% { opacity: 1; }
  100% { opacity: 0; }
}

@keyframes account-circuit-grow {
  0% { stroke-dashoffset: 100; }
  34%,
  100% { stroke-dashoffset: 0; }
}

@keyframes account-circuit-tip-move {
  0% { offset-distance: 0%; }
  34%,
  100% { offset-distance: 100%; }
}

@keyframes account-circuit-tip-fade {
  0% { opacity: 0; }
  3%,
  32% { opacity: 1; }
  38%,
  100% { opacity: 0; }
}

// 短划头部在 66% 到达终点（dashoffset 0 时短划尾端位于起点，-86 时头部位于终点）
@keyframes account-circuit-travel {
  0%,
  38% { stroke-dashoffset: 14; }
  66%,
  100% { stroke-dashoffset: -86; }
}

@keyframes account-circuit-fade {
  0%,
  38% { opacity: 0; }
  42%,
  62% { opacity: 1; }
  68%,
  100% { opacity: 0; }
}

@keyframes account-circuit-node {
  0%,
  28% {
    opacity: 0;
    transform: scale(1);
  }
  34%,
  62% {
    opacity: 0.28;
    transform: scale(1);
    animation-timing-function: cubic-bezier(0.2, 0.8, 0.3, 1);
  }
  67% {
    opacity: 0.95;
    transform: scale(1.5);
    animation-timing-function: ease-out;
  }
  86%,
  100% {
    opacity: 0.28;
    transform: scale(1);
  }
}

@keyframes account-circuit-ring {
  0%,
  64% {
    opacity: 0;
    transform: scale(1);
  }
  66% { opacity: 0.6; }
  86%,
  100% {
    opacity: 0;
    transform: scale(4);
  }
}

@media (max-width: 700px) {
  .account-modal-backdrop {
    padding: 12px;
  }

  .account-modal-card {
    height: min(760px, calc(100vh - 24px));
  }

  .account-art,
  .is-register .account-art,
  .account-art.is-moving-to-register,
  .account-art.is-moving-to-login {
    right: 0;
    left: 0;
    animation: none;
    bottom: auto;
    width: 100%;
    height: 170px;
    transform: none;
    clip-path: polygon(0 0, 100% 0, 100% 78%, 0 100%);
  }

  .account-form-panel,
  .is-register .account-form-panel {
    top: 170px;
    right: 0;
    width: 100%;
    align-items: start;
    padding: 24px;
    transform: none;
  }

  .account-art-copy,
  .is-register .account-art-copy {
    right: 28px;
    bottom: 40px;
    left: 28px;
    width: auto;
    transform: none;
  }

  .account-art-copy strong {
    font-size: 18px;
  }

  .account-close,
  .is-register .account-close {
    border-color: rgb(255 255 255 / 0.16);
    color: var(--account-art-text);
  }
}

// 编辑时使用完整面板居中表单；覆盖窄窗口品牌区占位，滚动只作用于表单内容。
.is-edit-profile .account-form-panel {
  inset: 0;
  width: 100%;
  align-items: safe center;
  padding: 28px 24px;
  overflow-y: auto;
  transform: none;
}

.is-edit-profile .account-form-inner {
  max-width: 400px;
}

.account-close.is-edit-profile-close {
  border-color: var(--ds-border-default);
  color: var(--ds-text-primary);
}

@media (prefers-reduced-motion: reduce) {
  .account-art,
  .account-art-copy,
  .account-form-panel,
  .account-close,
  .account-secondary,
  .account-submit,
  .account-submit svg {
    transition: none;
  }

  .account-art.is-moving-to-register,
  .account-art.is-moving-to-login {
    animation: none;
  }

  .account-circuit-pulse,
  .account-circuit-ring,
  .account-circuit-tip {
    display: none;
    animation: none;
  }

  .account-circuit-line,
  .account-circuit-trace,
  .account-circuit-node,
  .is-spinning {
    animation: none;
  }

  .account-form-forward-enter-active,
  .account-form-forward-leave-active,
  .account-form-backward-enter-active,
  .account-form-backward-leave-active {
    transition: opacity 160ms ease;
  }

  .account-edit-open-enter-active,
  .account-edit-open-leave-active,
  .account-edit-return-enter-active,
  .account-edit-return-leave-active {
    transition: opacity 160ms ease;
  }

  .account-edit-open-enter-from,
  .account-edit-open-leave-to,
  .account-edit-return-enter-from,
  .account-edit-return-leave-to {
    transform: none;
  }

  .account-form-forward-leave-to,
  .account-form-forward-enter-from,
  .account-form-backward-leave-to,
  .account-form-backward-enter-from {
    transform: none;
  }
}
</style>
