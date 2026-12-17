import {$,esc,brand,app,panel,sheet,dismiss,backPanel,api,toast} from './ui.js'

import {linked,platforms,available,primary,channel,endpoint,platformTabs,homeProfile,canLink} from './platforms.js'
import {neteaseLogin} from './netease-login.js'

export function loginFields(setup,join=false){
  const code = new URLSearchParams(location.hash.slice(1)).get('setup')||''
  if(code) history.replaceState(null,'',location.pathname)
  const name = '<label>成员名<input name="name" autocomplete="username" maxlength="24" required placeholder="家里怎么称呼你" autofocus></label>'
  const password = '<label>家庭登录密码<input type="password" name="password" required minlength="8" autocomplete="'+(setup||join?'new-password':'current-password')+'" placeholder="至少 8 个字符"></label>'
  const signIn = '<div class="login-password"><label for="family-password">家庭登录密码</label>'+
    '<div><input id="family-password" type="password" name="password" required minlength="8" autocomplete="current-password" aria-describedby="password-help login-message">'+
    '<button type="button" data-reveal aria-label="显示密码">显示</button></div>'+
    '<small id="password-help">使用在听家庭账号的密码，至少 8 个字符。</small></div>'
  const setupCode = setup?'<label>一次性初始化码<input name="setup" autocomplete="one-time-code" required value="'+esc(code)+'" placeholder="由 Mac mini 生成"></label>':''
  return name+(setup||join?password:signIn)+setupCode+'<span id="login-message" class="warn" role="alert"></span><button type="submit" class="primary full">'+(setup?'创建家庭':join?'添加成员':'登录')+'</button>'
}
export function login(setup) {
  app.innerHTML='<div class="welcome"><section class="welcome-box">'+brand+'<div class="intro-art" aria-hidden="true"><span></span><i></i></div><h1>'+(setup?'先认识一下你':'欢迎回家')+'</h1><p>'+(setup?'创建家庭管理员，之后可以邀请家人。':'用家庭成员账号登录，继续上次的音乐。')+'</p><form>'+loginFields(setup)+'</form></section></div>'
  bindLogin($('form',app))
}
function bindLogin(form){
  const submit=$('[type=submit]',form),warn=$('.warn',form)
  const {name,password,setup}=form.elements
  const reveal=$('[data-reveal]',form)
  if(reveal)reveal.onclick=()=>{
    const show=password.type==='password'
    password.type=show?'text':'password'
    reveal.textContent=show?'隐藏':'显示'
    reveal.setAttribute('aria-label',show?'隐藏密码':'显示密码')
  }
  function clear(){
    warn.textContent=''
    for(const field of [name,password])field.removeAttribute('aria-invalid')
  }
  function invalid(field,message){
    warn.textContent=message
    field.setAttribute('aria-invalid','true')
    field.focus()
    field.select()
    warn.scrollIntoView({block:'nearest'})
  }
  form.dataset.login=''
  form.oninput=clear
  // Keep setup-code validation native. Sign-in errors stay in the sheet.
  form.noValidate=!setup
  form.onsubmit=async e=>{
    e.preventDefault()
    if(submit.disabled)return
    clear()
    if(!name.value.trim())return invalid(name,'请输入家庭成员名')
    if([...password.value].length<8)return invalid(password,'家庭登录密码至少需要 8 个字符')
    const label=submit.textContent
    submit.disabled=true
    submit.textContent=setup?'正在创建…':'正在登录…'
    try{
      const state=await api('session',Object.fromEntries(new FormData(form)))
      if(!state?.user||state.guest)throw new Error('登录未完成，请重试')
      location.reload()
    }catch(err){
      submit.disabled=false
      submit.textContent=label
      if(!setup&&(err.status===401||err.message==='登录信息不正确，请重新输入')){
        invalid(password,'成员名或密码不正确，请检查后重试')
      }else{
        warn.textContent=err.message
        warn.scrollIntoView({block:'nearest'})
      }
    }
  }
}
export function accessSettings(s){
  if(!s.user.admin)return '<button class="soft full" data-link="login">'+(s.guest?'登录家庭账号':'登录管理员账号')+'</button>'
  if(s.pairOnly)return ''
  return '<label class="voice-switch guest-access"><span>免登录使用</span>'+
    '<input type="checkbox" role="switch" id="guest-access" aria-describedby="guest-scope" '+(s.guestAccess?'checked':'')+'>'+
    '<small id="guest-scope">局域网内可切换音乐身份、修改个人收藏、控制音箱、查看小爱音乐指令和播放诊断、管理已发现的输出</small></label>'
}
export function bindAccess(refresh){
  const input=$('#guest-access',sheet)
  if(!input)return
  const members=$('#household-members',sheet)
  input.onchange=async()=>{
    const enabled=input.checked
    input.disabled=true
    try{
      await api('guest-access',{enabled})
      members.open=!enabled
      await refresh()
    }catch(err){
      input.checked=!enabled
      toast(err.message)
    }finally{input.disabled=false}
  }
}
function row(icon,label,sub,action,title){
  const button=action?'<button class="soft" data-link="'+action+'">'+title+'</button>':''
  return '<div class="acrow"><span class="service '+icon+'" aria-hidden="true">'+(icon==='mi'?'米':icon==='qq'?'♪':'♫')+'</span><div><b>'+esc(label)+'</b><small>'+esc(sub)+'</small></div>'+button+'</div>'
}
export function links(s,musicOnly=false){
  const all=platforms(s),live=available(s)
  const home=homeProfile(s),editable=canLink(s)
  if(!editable&&!all.some(p=>p.linked))return row('cloud','家庭音乐','等待管理员连接')
  let html=all.filter(p=>editable||p.linked).map(p=>{
    const ready=linked(p)
    const info=(p.name||'已连接')+(p.vip?' · VIP':'')
    const hint=ready?(editable?info+(home?' · 家庭默认':''):'全家共用 · 由管理员管理')
      :p.expired?(editable?'请重新扫码':'请管理员重新连接')
      :editable?'连接后读取推荐、红心和歌单':'等待管理员连接'
    return row(p.id==='netease'?'cloud':esc(p.id),p.label,hint,editable?esc(channel(p)):'',ready?'换账号':'扫码登录')
  }).join('')
  if(!s.user.admin||musicOnly)return html
  if(live.length>1)html+='<div class="preferred"><b>默认音乐平台</b>'+
   platformTabs(live,primary(s)?.id,'prefer','默认音乐平台')+
   '<small>家庭默认身份优先使用这个平台点歌。</small></div>'
  html+=row('mi','小米账号',s.mi?'已连接 · '+s.rooms.filter(d=>!d.output).length+' 台音箱':'用米家 App 扫码发现音箱','mi',s.mi?'重新连接':'扫码登录')
  if(s.mi&&s.pairOnly) html+='<div class="devices"><div>'+s.rooms.map(d=>'<span>'+esc(d.name)+'</span>').join('')+'</div><button class="text" data-link="sync">同步音箱</button></div>'
  return html
}
export async function syncSpeakers(button,refresh,admin){
  if(!admin){
    panel('登录家庭账号','<p>同步小米音箱需要家庭管理员权限。登录后，请回到设备菜单再次点击「同步小米音箱」。</p><form>'+loginFields(false)+'</form>')
    bindLogin($('form',sheet))
    return
  }
  const label=button.lastChild,original=label.textContent
  button.disabled=true
  label.textContent='同步中…'
  try{
    const {count}=await api('mi/sync',{})
    await refresh()
    toast(count===0?'小米账号下未发现小爱音箱，已保留原列表':'已同步 '+count+' 台小米音箱')
  }catch(e){toast(e.message)}
  finally{button.disabled=false;label.textContent=original}
}
export function bindLinks(node,refresh){
  const prefs=node.querySelectorAll('[data-prefer]')
  for(const b of prefs)b.onclick=async()=>{
    if(b.getAttribute('aria-pressed')==='true')return
    prefs.forEach(el=>el.disabled=true)
    try{
      await api('music/preferred',{provider:b.dataset.prefer})
      await refresh()
      toast('默认使用'+b.textContent)
    }catch(e){toast(e.message)}
    finally{prefs.forEach(el=>el.disabled=false)}
  }
  for (const b of node.querySelectorAll('[data-link]')) b.onclick=async()=>{
    const type=b.dataset.link
    if(type==='login'){
      panel('登录家庭账号','<form>'+loginFields(false)+'</form>')
      bindLogin($('form',sheet))
      return
    }
    if(type==='sync')return syncSpeakers(b,refresh,true)
    if(type==='out'){await api('logout',{});window.dispatchEvent(new Event('zaiting:logout'));location.reload();return}
    qr(type,refresh)
  }
}
export function pairing(s){
  app.innerHTML='<div class="welcome"><section class="welcome-box wide">'+brand+'<h1>把音乐带回家</h1><p>你好，'+esc(s.user.name)+(s.user.admin?'。先连接全家共用的音乐和音箱。':'。管理员正在设置家庭服务。')+'</p><div class="connect">'+links(s)+'</div><div id="readtest"></div><footer><span>仅连接账号 · 语音接管关闭</span><button class="text" data-link="out">退出登录</button></footer></section></div>'
  bindLinks(app,async()=>pairing(await api('state')))
  if(primary(s)) checkLibrary($('#readtest'))
}
async function checkLibrary(node){
  node.innerHTML='<p>正在读取每日推荐和歌单…</p>'
  const results=await Promise.allSettled(['daily','lists'].map(k=>api('library?source='+k)))
  const [daily,lists]=results
  const liked=lists.value?.lists?.find(l=>l.liked)
  node.innerHTML='<div class="verify">'+[daily.value?'每日推荐 '+(daily.value.songs?.length||0)+' 首':daily.reason.message,lists.value?'歌单 '+(lists.value.lists?.length||0)+' 张':lists.reason.message,liked?'我喜欢的音乐 '+liked.count+' 首':''].map(x=>esc(x)).filter(Boolean).join('　')+'</div>'
}
function qr(type,refresh){
  if(type==='music')return neteaseLogin(refresh)
  const mi=type==='mi',appName=mi?'米家':'QQ 音乐'
  let url, timer,closed=false,done=false,active=false,id=''
  const controller=new AbortController()
  panel(mi?'连接小米账号':'连接'+appName,'<div class="qr"><div id="qrpic">正在获取二维码…</div><h3>用'+appName+' App 扫一扫</h3>'+(mi?'<small>新音箱默认开启小爱点歌，会读取最近的小爱对话。家庭成员和免登录访客可查看识别出的音乐指令。可在家庭设置中逐台关闭。</small>':'<small>家庭默认身份将使用此账号的推荐、红心和歌单。</small>')+'<p id="wait">扫码后，请在手机上确认登录</p><button id="again" class="soft" hidden>重新获取</button></div>',()=>{
    closed=true;clearTimeout(timer)
    if(url) URL.revokeObjectURL(url)
    controller.abort()
    if(!done&&active) api(endpoint(type,'cancel'),{id}).catch(()=>{})
  })
  const fail=text=>{
    if(closed)return
    $('#wait').textContent=text
    $('#qrpic').textContent='请重新扫码'
    $('#again').hidden=false
  }
  $('#again').onclick=()=>{backPanel();qr(type,refresh)}
  const poll=async()=>{
    if(closed)return
    try{
      const {state}=await api(mi?'mi/check?id='+encodeURIComponent(id):endpoint(type,'check'),mi?undefined:{},controller.signal)
      if(closed)return
      if(['done','linked'].includes(state)){
        done=true;dismiss();await refresh();toast('账号已连接');return
      }
      if(['expired','failed'].includes(state)){fail(state==='expired'?'二维码已过期':'没有连接成功，请稍后再试');return}
      if(['scanned','confirming'].includes(state))$('#wait').textContent='已扫码，请在手机上确认'
      timer=setTimeout(poll,1800)
    }catch(e){fail(e.message)}
  }
  ;(async()=>{
    try{
      const data=await api(endpoint(type,'start'),{},controller.signal)
      active=true;id=data.id||''
      const image=mi?await api('mi/image?id='+encodeURIComponent(id),undefined,controller.signal):data
      if(closed)return
      url=URL.createObjectURL(image)
      const img=new Image()
      img.alt=appName+'登录二维码';img.src=url
      if(type==='qq')img.className='qr-qq'
      $('#qrpic').replaceChildren(img)
      timer=setTimeout(poll,1600)
    }catch(e){fail(e.message)}
  })()
}
