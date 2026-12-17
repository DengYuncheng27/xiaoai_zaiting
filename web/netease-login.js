import {$,api,backPanel,dismiss,panel,selectedProfile,sheet,toast} from './ui.js'

// One panel, one profile, one scan. The upstream key and login cookies
// stay on the host. Only the isolated verification origin runs vendor JS.
export function neteaseLogin(refresh){
  const profile=selectedProfile()
  const id=Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,'0')).join('')
  const controller=new AbortController()
  const request=(action,proof)=>api('music/'+action,{id,proof},controller.signal,profile)
  let url,timer,timeout,frame,origin,done=false
  panel('连接网易云音乐','<div class="qr"><div id="qrpic">正在获取二维码…</div>'+
    '<h3>用网易云音乐 App 扫一扫</h3><p id="wait" role="status">扫码后，请在手机上确认登录</p>'+
    '<button id="qr-open" class="primary" hidden>继续安全验证</button>'+
    '<button id="again" class="soft" hidden>重新获取二维码</button></div>',()=>{
    clearTimeout(timer)
    removeFrame()
    if(url)URL.revokeObjectURL(url)
    controller.abort()
    if(!done)api('music/cancel',{id},undefined,profile).catch(()=>{})
  })
  const pic=$('#qrpic',sheet),title=$('.qr h3',sheet),wait=$('#wait',sheet)
  const verify=$('#qr-open',sheet),again=$('#again',sheet)
  const active=()=>!controller.signal.aborted && profile===selectedProfile() && wait.isConnected
  function removeFrame(){
    clearTimeout(timeout)
    frame?.remove()
    frame=null
  }
  function fail(message){
    if(!active())return
    removeFrame()
    pic.hidden=title.hidden=verify.hidden=true
    wait.textContent=message
    again.hidden=false
  }
  function tryAgain(message){
    removeFrame()
    wait.textContent=message
    verify.hidden=false
    again.hidden=false
  }
  function challenge(site){
    let target
    try{target=new URL(site)}catch{}
    if(!target || target.protocol!==location.protocol || target.hostname!==location.hostname ||
        target.origin!==site || target.origin===location.origin || !target.port){
      fail('安全验证页未启用，请检查家庭主机的验证端口')
      return
    }
    origin=site
    pic.hidden=true
    title.textContent='网易云音乐需要确认是你本人'
    wait.textContent='继续后，网易易盾会使用浏览器和网络信息进行验证。无需重新扫码。'
    verify.hidden=false
  }
  verify.onclick=()=>{
    if(!active() || frame || !origin)return
    verify.hidden=again.hidden=true
    wait.textContent='正在加载网易易盾…'
    const f=document.createElement('iframe')
    f.title='网易易盾安全验证'
    f.referrerPolicy='no-referrer'
    f.setAttribute('sandbox','allow-scripts allow-same-origin')
    f.style.cssText='display:block;width:100%;height:334px;border:0'
    f.addEventListener('load',()=>{
      if(active() && frame===f)f.contentWindow.postMessage('start-music-verification',origin)
    },{once:true})
    f.src=origin+'/music-verification'
    frame=f
    timeout=setTimeout(()=>tryAgain('验证加载超时，请检查家庭主机的验证端口和网络后重试'),22000)
    verify.before(f)
  }
  window.addEventListener('message',event=>{
    if(!active() || !frame || !event.isTrusted || event.source!==frame.contentWindow ||
        event.origin!==origin || event.data?.kind!=='music-verification')return
    const {status,proof}=event.data
    if(status==='ready'){
      clearTimeout(timeout)
      wait.textContent='请完成下方的安全验证'
    }else if(status==='unavailable'){
      tryAgain('暂时无法加载验证，请检查网络后重试')
    }else if(status==='closed'){
      tryAgain('验证已关闭，可以继续这次登录')
    }else if(status==='complete'){
      if(typeof proof!=='string'||!proof.trim()||new TextEncoder().encode(proof).length>4096){
        tryAgain('没有收到有效的验证结果，请重新验证')
        return
      }
      removeFrame()
      wait.textContent='正在向网易云确认…'
      void poll(proof)
    }
  },{signal:controller.signal})
  async function poll(proof){
    if(!active())return
    try{
      const {state,verification}=await request('check',proof)
      if(!active())return
      if(state==='done'){
        done=true
        dismiss()
        try{await refresh();toast('网易云音乐已连接')}catch(err){toast(err.message)}
        return
      }
      if(state==='verification'){challenge(verification);return}
      if(state==='expired'){fail('二维码已过期，请重新扫码');return}
      if(state==='scanned')wait.textContent='已扫码，请在手机上确认'
      timer=setTimeout(poll,2000)
    }catch(err){fail(err.message)}
  }
  again.onclick=()=>{backPanel();neteaseLogin(refresh)}
  request('start').then(data=>{
    if(!active())return
    url=URL.createObjectURL(data)
    const img=new Image()
    img.alt='网易云音乐登录二维码'
    img.src=url
    pic.replaceChildren(img)
    timer=setTimeout(poll,1800)
  }).catch(err=>fail(err.message))
}
