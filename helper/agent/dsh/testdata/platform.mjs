// 测试专用：只允许访问本机随机回调端口，平台响应均为虚构数据。
const local = globalThis.fetch
globalThis.fetch = async (input, init) => {
  const url = new URL(input.url ?? input)
  let data
  if (url.pathname.endsWith('/auth_init')) {
    const payload = JSON.parse(init.body)
    const callback = new URL(payload.redirect_uri)
    if (callback.hostname !== '127.0.0.1') throw Error('非本机回调')
    callback.searchParams.set('code','test')
    callback.searchParams.set('state',payload.state)
    setTimeout(() => local(callback,{redirect:'manual'}),800)
    data = {authorize_url:url.origin+'/dsh/authorize?authorize_id=test',expires_in:60,authorize_id:'test'}
  } else if (url.pathname.endsWith('/auth_exchange')) {
    data = {user:null,token:'dsh_test_token',authorized_url:url.origin+'/dsh/authorized?result=test&locale=zh_CN'}
  } else if (url.pathname.endsWith('/current')) {
    data = {id:'test-user',id_profile:{name:'Test Account',picture:null},email:'test@example.invalid'}
  } else if (url.pathname.endsWith('/models')) {
    return Response.json({data:[{
      id:'deepseek-flash',name:'DeepSeek-V4.1-Flash',max_output_tokens:8192,
      effort:{supported_levels:['low','high','max'],default_level:'high'},
    }]})
  } else {
    data = {normal_wallets:[{currency:'CNY',balance:'1.23456'}],bonus_wallets:[{currency:'CNY',balance:'0.5'}]}
  }
  return Response.json({code:0,data:{biz_code:0,biz_msg:'',biz_data:data}})
}
