import {lineAt} from './lrc.js'

// Only show the three dots before an actual upcoming line. A gap in the
// LRC alone might be a long-held note. Wait for a marked end or a YRC cue.
export function restAt(lines,i,ms){
 const next=lines[i+1]
 if(!next||next.at==null)return null
 const start=i<0?0:lines[i].end
 if(start==null||next.at-start<4000||ms<start||ms>=next.at)return null
 return {index:i+1,progress:(ms-start)/(next.at-start)}
}

// Word highlighting requires actual time cues. Letter counts cannot
// distinguish a held note from silence or a quick run of syllables.
export function tokensFor(line,until=Infinity){
 if(line.at==null||!line.words?.length)return []
 const stop=Math.min(line.end??Infinity,until)
 return line.words.map(w=>({text:w.text,at:w.at,end:Math.min(w.end??Math.min(w.at+1200,stop),stop)}))
}

// Only the current sentence contains word nodes. A clock tick changes the
// active word and any newly crossed ones, never the surrounding lyric list.
export class SungLine{
 constructor(el,line,until){
  this.el=el
  this.text=line.text
  this.tokens=tokensFor(line,until)
  this.index=-1
  if(!this.tokens.length)return
  this.nodes=this.tokens.map(w=>{
   const node=document.createElement('span')
   node.textContent=w.text
   return node
  })
  el.replaceChildren(...this.nodes)
  el.classList.add('singing')
 }
 update(ms,reduce){
  if(!this.nodes)return
  const at=lineAt(this.tokens,ms)
  if(this.index!==at){
   const old=this.index
   this.nodes[old]?.style.removeProperty('--fill')
   for(let i=Math.max(0,Math.min(old,at));i<=Math.max(old,at);i++){
    this.nodes[i].className=i<at?'sung':''
   }
   this.index=at
   this.fill=undefined
  }
  if(at<0)return
  const w=this.tokens[at]
  const fill=reduce||ms>=w.end?100:Math.round(100*(ms-w.at)/(w.end-w.at))
  if(this.fill===fill)return
  this.fill=fill
  const node=this.nodes[at]
  if(fill===100){
   node.className='sung'
   node.style.removeProperty('--fill')
  }else{
   if(node.className!=='note-fill')node.className='note-fill'
   node.style.setProperty('--fill',fill+'%')
  }
 }
 clear(){
  this.el.classList.remove('singing')
  this.el.textContent=this.text
 }
}

export function restDots(){
 const dots=document.createElement('span')
 dots.className='lyric-rest'
 dots.setAttribute('aria-hidden','true')
 for(let i=0;i<3;i++)dots.append(document.createElement('i'))
 return dots
}
export function lightDots(dots,progress,reduce){
 const count=Math.min(3,3*progress)
 for(let i=0;i<3;i++){
  const part=Math.max(0,Math.min(1,count-i))
  const value=String((22+Math.round(78*(reduce?Math.round(part):part)))/100)
  const style=dots.children[i].style
  if(style.opacity!==value)style.opacity=value
 }
}
