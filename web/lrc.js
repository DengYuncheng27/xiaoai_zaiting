// Handle standard LRC, repeated timestamps, untimed text and optional translations.
const stamp=/\[(\d{1,3}):([0-5]\d)(?:[.:](\d{1,3}))?\]/g
function parse(text){
 const adjustment=Number(text.match(/\[offset:\s*([+-]?\d+)\s*\]/i)?.[1])||0
 const timed=new Map(),plain=[]
 for(const raw of text.split(/\r?\n/).slice(0,4000)){
  const marks=[...raw.matchAll(stamp)]
  const line=raw.replace(stamp,'').replace(/\[(?:ar|al|ti|by|re|length|ve|offset):[^\]]*\]/gi,'').trim()
  if(!line)continue
  if(!marks.length){plain.push({at:null,text:line});continue}
  for(const [,min,sec,part=''] of marks){
   const at=Math.max(0,(Number(min)*60+Number(sec))*1000+Number(part.padEnd(3,'0'))-adjustment)
   const found=timed.get(at)
   if(!found)timed.set(at,{at,text:line})
   else if(found.text!==line)found.text+='\n'+line
   if(timed.size>=2500)break
  }
  if(timed.size>=2500)break
 }
 return timed.size?[...timed.values()].sort((a,b)=>a.at-b.at):plain
}

export function linesFor({original='',translation='',instrumental=false}){
 if(instrumental)return []
 const lines=parse(original)
 if(!translation||lines[0]?.at==null)return lines
 const alt=parse(translation)
 if(alt[0]?.at==null)return lines
 let i=0
 for(const t of alt){
  while(i+1<lines.length&&Math.abs(lines[i+1].at-t.at)<Math.abs(lines[i].at-t.at))i++
  const l=lines[i]
  if(Math.abs(t.at-l.at)<=350&&l.text!==t.text&&!l.translation)l.translation=t.text
 }
 return lines
}
export function lineAt(lines,ms){
 if(!lines.length||lines[0].at==null)return -1
 let lo=0,hi=lines.length
 while(lo<hi){
  const m=(lo+hi)>>>1
  if(lines[m].at<=ms)lo=m+1
  else hi=m
 }
 return lo-1
}
