// Only the depth crosses the browser history boundary. Never put search text,
// music metadata, device IDs or a replayable command in a history entry.
const layers=[]
const page=Date.now()
const depth=()=>history.state?.ztPage===page?history.state.depth:0
let travelling=false
history.scrollRestoration='manual'

function syncHistory(){
 if(travelling)return
 const current=depth()
 if(current>layers.length){
  travelling=true
  history.go(layers.length-current)
  return
 }
 for(let i=current;i<layers.length;i++)history.pushState({ztPage:page,depth:i+1},'')
}
function unwind(count){
 while(layers.length>count)layers.pop().close()
}
window.addEventListener('popstate',()=>{
 // Closing a sheet is synchronous. A quick new click can open another one
 // before history.go() delivers its acknowledgement.
 if(!travelling)unwind(depth())
 travelling=false
 syncHistory()
})
export function pushLayer(close){
 const layer={close}
 layers.push(layer)
 syncHistory()
 return ()=>{
  const index=layers.indexOf(layer)
  if(index===-1)return
  unwind(index)
  syncHistory()
 }
}
