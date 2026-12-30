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

// 浏览器回调、授权码校验和凭证提交全部交给官方组件，回调只监听本机随机端口。
async function run(action) {
  await ctx.plugin(LocalCredentialProvider, {path:resolve('credentials.yaml'), watch:false})
  await ctx.plugin(Authorization)
  if (action === 'login' || action === 'check') await ctx.plugin(WebServer, {host:'127.0.0.1',port:0})
  await ctx.plugin(Account)
  const account = ctx.deepseekAccount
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
  const format = rows => rows.map(row => row.currency+' '+row.balance).join(' / ')
  send({status:'connected',name:profile.value.name || '',balance:wallet?.status==='ready'?format(wallet.value):'',
    bonus:wallet?.status==='ready'?format(wallet.bonusWallets || []):''})
}

try { await run(process.argv[2]) }
finally { await ctx.fiber.dispose() }
