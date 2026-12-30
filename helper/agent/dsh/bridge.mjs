// 仅在独立进程中加载官方账号组件，凭证由 DSH 管理，标准输出只发送界面所需信息。
import { Context } from '@deepseek-ai/cordis'
import Authorization from '@deepseek-ai/dsh-authorization'
import { LocalCredentialProvider } from '@deepseek-ai/dsh-credentials-local'
import Account from '@deepseek-ai/dsh-deepseek-account'
import WebServer from '@deepseek-ai/dsh-host-webserver'
import { setTimeout as delay } from 'node:timers/promises'
import { resolve } from 'node:path'

const ctx = new Context()
const client = {locale:'zh-CN', version:'0.4.0-rc.2', timezoneOffsetSeconds:-new Date().getTimezoneOffset()*60}
const send = data => console.log(JSON.stringify(data))
const userAgent = 'deepseek-harness/0.4.0-rc.2 (+https://github.com/deepseek-ai/deepseek-harness)'
const modelsURL = 'https://api.deepseek.com/models'

// 金额统一保留两位小数，避免服务端长小数直接暴露在界面上。
function formatMoney(value) {
  const number = Number(value)
  return Number.isFinite(number) ? number.toFixed(2) : String(value ?? '')
}
const format = rows => rows.map(row => row.currency + ' ' + formatMoney(row.balance)).join(' / ')

// 通过官方组件取得账号授权头，仅返回给盒子后端用于请求固定官方终点。
async function auth(endpoint) {
  const credential = await ctx.deepseekAccount.resolveRequestCredential(endpoint)
  if (!credential?.headers) return send({status:'signed-out'})
  send({status:'connected', headers:credential.headers})
}

// 账号模型列表保留 OpenAI /models 默认格式，模型专用字段由后端格式注册表适配。
async function models() {
  const credential = await ctx.deepseekAccount.resolveRequestCredential(modelsURL)
  if (!credential?.headers) return send({status:'signed-out'})
  let response
  try {
    response = await fetch(modelsURL, {
      method: 'GET', redirect: 'error',
      headers: {accept:'application/json', 'user-agent':userAgent, ...credential.headers},
    })
  } catch {
    return send({status:'failed'})
  }
  if (!response.ok) return send({status:'failed'})
  let payload
  try { payload = await response.json() } catch { return send({status:'failed'}) }
  if (!payload || typeof payload !== 'object' || !Array.isArray(payload.data)) return send({status:'failed'})
  send({status:'connected', models:payload})
}

// 服务端拒绝账号令牌时通过官方组件移除本地凭证，避免重复携带失效令牌。
async function reject(endpoint) {
  const credential = await ctx.deepseekAccount.resolveRequestCredential(endpoint)
  if (credential?.reject) await credential.reject()
  const state = await ctx.deepseekAccount.getState()
  send({status:state.status === 'credential-stored' ? 'connected' : 'signed-out'})
}

// 浏览器回调、授权码校验和凭证提交全部交给官方组件，回调只监听本机随机端口。
async function run(action) {
  await ctx.plugin(LocalCredentialProvider, {path:resolve('credentials.yaml'), watch:false})
  await ctx.plugin(Authorization)
  if (action === 'login' || action === 'check') await ctx.plugin(WebServer, {host:'127.0.0.1',port:0})
  await ctx.plugin(Account)
  const account = ctx.deepseekAccount
  if (action === 'auth') return auth(process.argv[3])
  if (action === 'models') return models()
  if (action === 'reject') return reject(process.argv[3])
  let state = await account.getState()
  if (action === 'logout') state = await account.signOut(client)
  if (action === 'login' && state.status === 'signed-out') {
    state = await account.startSignIn(client,ctx.webServer.getOrigin(),'web')
    let opened = false
    while (state.status === 'signed-out') {
      const attempt = state.attempt
      if (!attempt || ['expired','cancelled','failed'].includes(attempt.phase)) throw Error('authorization')
      if (!opened && attempt.phase === 'waiting-browser' && attempt.authorizeUrl) {
        send({url:attempt.authorizeUrl})
        opened = true
      }
      await delay(300)
      state = await account.getState()
    }
    // 等待官方组件提交浏览器完成页。
    await delay(500)
  }
  if (state.status !== 'credential-stored') return send({status:'signed-out'})
  const profile = await account.getProfile(client)
  if ((await account.getState()).status !== 'credential-stored') return send({status:'signed-out'})
  if (profile?.status !== 'ready') return send({status:'unverified'})
  const wallet = await account.getBalance(client)
  if ((await account.getState()).status !== 'credential-stored') return send({status:'signed-out'})
  send({status:'connected',name:profile.value.name || '',balance:wallet?.status==='ready'?format(wallet.value):'',
    bonus:wallet?.status==='ready'?format(wallet.bonusWallets || []):''})
}

try { await run(process.argv[2]) }
finally { await ctx.fiber.dispose() }
