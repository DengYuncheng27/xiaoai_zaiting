// All positions are milliseconds on the recording's clock. Keep the ordinary
// LRC as a fallback, including the empty timestamps which signal pauses.
const stamp=/\[(\d{1,3}):([0-5]?\d)(?:[.:](\d{1,3}))?\]/g
const inline=/<(\d{1,3}):([0-5]?\d)(?:[.:](\d{1,3}))?>/g
const shift=text=>Math.max(-60000,Math.min(60000,Number(text.match(/\[offset:\s*([+-]?\d+)\s*\]/i)?.[1])||0))
const at=([,m,s,f=''],offset)=>Math.max(0,(Number(m)*60+Number(s))*1000+Number(f.padEnd(3,'0'))-offset)
const ordered=(a,b)=>a.at-b.at

// Enhanced LRC marks syllable starts with <mm:ss.xx>. The last tag may
// have no text, in which case it gives the exact end of the final word.
function enhanced(raw,start,offset){
 const marks=[...raw.matchAll(inline)]
 if(!marks.length||marks.length>512)return
 const words=[]
 let time=start,from=0
 for(const mark of marks){
  const end=at(mark,offset)
  const text=raw.slice(from,mark.index)
  if(end<time||end===time&&text.trim())return
  if(text)words.push({at:time,end,text})
  from=mark.index+mark[0].length
  time=end
 }
 if(raw.slice(from))words.push({at:time,text:raw.slice(from)})
 return words.length?words:undefined
}

function parse(text){
 const offset=shift(text)
 const timed=new Map(),plain=[],stops=[]
 for(const raw of text.split(/\r\n?|\n/,4000)){
  const marks=[...raw.matchAll(stamp)]
  const value=raw.replace(stamp,'').replace(/\[(?:ar|al|ti|by|re|length|ve|offset):[^\]]*\]/gi,'').trim()
  const line=value.replace(inline,'').trim()
  if(!marks.length){
   if(line&&!line.startsWith('{"t":'))plain.push({at:null,text:line})
   continue
  }
  for(const mark of marks){
   const start=at(mark,offset)
   if(!line){stops.push(start);continue}
   const found=timed.get(start)
   if(!found){
    const row={at:start,text:line}
    if(marks.length===1&&value.includes('<')){
     const words=enhanced(value,start,offset)
     if(words){
      row.words=words
      if(words.at(-1).end!=null)row.end=words.at(-1).end
     }
    }
    timed.set(start,row)
   }else if(found.text!==line){
    found.text+='\n'+line
    delete found.words
    delete found.end
   }
   if(timed.size>=2500)break
  }
  if(timed.size>=2500||stops.length>=4000)break
 }
 if(!timed.size)return plain
 const lines=[...timed.values()].sort(ordered)
 stops.sort((a,b)=>a-b)
 let j=0
 for(const [i,row] of lines.entries()){
  while(stops[j]<=row.at)j++
  if(!row.end&&stops[j]<(lines[i+1]?.at??Infinity))row.end=stops[j]
 }
 return lines
}

// NetEase YRC timestamps are absolute, not offsets into a line. Keep the
// actual gaps between syllables, even when the header spans the whole break.
function parseYRC(text){
 const rows=[],offset=shift(text)
 for(const raw of text.split(/\r\n?|\n/,4000)){
  const head=/^\s*\[(\d{1,9}),(\d{1,9})\]\s*/.exec(raw)
  if(!head||raw.length>16384)continue
  const body=raw.slice(head[0].length)
  const marks=[...body.matchAll(/\((\d{1,9}),(\d{1,8}),\d{1,8}\)/g)]
  if(!marks.length||marks[0].index||marks.length>512)continue
  const words=[]
  for(const [i,mark] of marks.entries()){
   const start=Number(mark[1])-offset
   const end=start+Number(mark[2])
   const text=body.slice(mark.index+mark[0].length,marks[i+1]?.index)
   if(!text||end<=start||start<Number(head[1])-offset-1000||start<(words.at(-1)?.at??-Infinity)){
    words.length=0
    break
   }
   if(words.length&&words.at(-1).end>start)words.at(-1).end=Math.max(0,start)
   words.push({at:Math.max(0,start),end:Math.max(0,end),text})
  }
  const value=words.map(w=>w.text).join('').trim()
  if(value)rows.push({at:words[0].at,end:words.at(-1).end,words,text:value})
  if(rows.length>=2500)break
 }
 return rows.sort(ordered)
}

// Some records front-load a dozen production credits a few milliseconds
// apart. Do not run the karaoke cursor over those as if they were vocals.
function vocals(rows){
 if(!rows.length||rows[0].at==null)return rows
 let i=0
 while(i<rows.length&&rows[i].at<60000&&/^(?:作[词曲]|编曲|制作人?|原唱|演唱|词曲|录音|混音|出品|监制|词|曲|producer|composer|lyricist)\s*[：:]/i.test(rows[i].text))i++
 if(i)while(i<rows.length&&rows[i].at<60000&&/^(?:[^\n:：]{1,26}\s[：:]\s|[（(]?未经.{0,8}(?:许可|授权))/.test(rows[i].text))i++
 return i<rows.length?rows.slice(i):rows
}

function translate(lines,text){
 if(!text||lines[0]?.at==null)return
 const alt=parse(text)
 if(alt[0]?.at==null)return
 let i=0
 for(const t of alt){
  while(i+1<lines.length&&Math.abs(lines[i+1].at-t.at)<Math.abs(lines[i].at-t.at))i++
  const l=lines[i]
  if(Math.abs(t.at-l.at)<=350&&l.text!==t.text&&!l.translation)l.translation=t.text
 }
}
const key=text=>text.replace(/[\s\p{P}]/gu,'').toLowerCase()

// The server already verified the platform ID. Reject truncated files and
// timestamps for longer cuts. Copy a missing translation only from the same
// phrase close in time, so a repeated chorus cannot steal an earlier translation.
export function communityLines(track,base,duration){
 const rows=track?.lines
 if(!rows?.length||!rows.some(l=>l.words?.length>1))return null
 if(duration>0&&rows.some(l=>l.end>duration+1500||l.at>=duration))return null
 if(!base.length||base[0].at==null)return rows
 if(rows.length<base.length*.45||base.at(-1).at>rows.at(-1).end+15000)return null
 let start=0,hits=0
 for(const line of rows){
  while(start<base.length&&base[start].at<line.at-3000)start++
  const text=key(line.text)
  for(let i=start;i<base.length&&base[i].at<=line.at+3000;i++){
   if(key(base[i].text)!==text)continue
   hits++
   if(!line.translation&&base[i].translation)line.translation=base[i].translation
   start=i+1
   break
  }
 }
 // Minor spelling and line splitting differences are normal across services.
 if(hits<Math.min(rows.length,base.length)*.35)return null
 return rows
}

export function linesFor({original='',translation='',instrumental=false,yrc='',ytranslation=''}){
 if(instrumental)return []
 const lines=vocals(parse(original))
 translate(lines,translation)
 if(!yrc)return lines
 const synced=vocals(parseYRC(yrc))
 if(!synced.length)return lines
 translate(synced,ytranslation||translation)
 if(lines[0]?.at==null)return synced
 // When both versions follow the same verse order, the YRC is primary.
 // Its spelling and even the start of the outro can differ from the LRC.
 if(lines.length===synced.length&&lines.filter((l,i)=>key(l.text)===key(synced[i].text)&&Math.abs(l.at-synced[i].at)<3500).length>=lines.length*.8){
  for(const [i,row] of synced.entries())if(!row.translation&&lines[i].translation)row.translation=lines[i].translation
  return synced
 }
 // Match repeated refrains in order. A missing, malformed or unrelated
 // timestamp must never shift every word in the rest of the song.
 let j=0
 for(const [i,row] of lines.entries()){
  while(j<synced.length&&synced[j].at<row.at-2500)j++
  const wanted=key(row.text)
  let best=-1
  for(let k=j;k<synced.length&&synced[k].at<=row.at+2500;k++){
   const w=synced[k]
   if(w.at<=(lines[i-1]?.at??-1)||w.at>=(lines[i+1]?.at??Infinity)||key(w.text)!==wanted)continue
   if(best<0||Math.abs(w.at-row.at)<Math.abs(synced[best].at-row.at))best=k
  }
  if(best<0)continue
  const hit=synced[best]
  if(!hit.translation&&row.translation)hit.translation=row.translation
  lines[i]=hit
  j=best+1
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
