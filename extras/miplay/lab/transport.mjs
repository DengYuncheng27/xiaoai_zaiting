// SPDX-License-Identifier: AGPL-3.0-only
// No LAN control port. The Mac test audio travels over the user's SSH session.
import {spawn} from 'node:child_process'
import {readFileSync} from 'node:fs'
import {createHash} from 'node:crypto'
import {createInterface} from 'node:readline'
import {once} from 'node:events'

export const now=()=>Number(process.hrtime.bigint()/1000n)

export function worker(cmd,args,label){
 const p=spawn(cmd,args,{windowsHide:true,stdio:['pipe','pipe','inherit']})
 const lines=createInterface({input:p.stdout,crlfDelay:Infinity})[Symbol.asyncIterator]()
 const done=once(p,'exit').then(([code])=>code,()=>-1)
 p.stdin.on('error',()=>{})
 async function read(ms=5000){
  let timer
  try{
   const line=await Promise.race([lines.next(),new Promise((_,reject)=>{
    timer=setTimeout(()=>reject(Error(label+' response timed out')),ms)
   })])
   if(line.done)throw Error(label+' disconnected')
   const obj=JSON.parse(line.value)
   if(typeof obj.error==='string')throw Error(label+' '+obj.error)
   return obj
  }finally{clearTimeout(timer)}
 }
 function send(data){
  if(p.stdin.writableEnded||p.stdin.destroyed)throw Error(label+' closed')
  p.stdin.write(data)
 }
 async function call(line,ms){send(line+'\n');return read(ms)}
 async function close(){
  if(p.exitCode!==null)return p.exitCode
  p.stdin.end('stop\n')
  const timer=setTimeout(()=>p.kill(),6000)
  try{return await done}finally{clearTimeout(timer)}
 }
 return {read,send,call,close,label}
}

function source(file){
 return readFileSync(new URL('../output/'+file,import.meta.url),'utf8').replaceAll('\r\n','\n').replace(/^#pragma once$/gm,'')
}

function remote(host,src,program,label){
 if(!/^(?:[\w.-]+@)?[\w][\w.-]*$/.test(host||''))throw Error('Set ZAITING_SSH to a trusted Mac SSH alias')
 const hash=createHash('sha256').update(src).digest('hex')
 const setup=`set -eu
umask 077
tmp=$(mktemp -d "/tmp/zaiting-speaker.XXXXXXXX")
cleanup() { rm -f -- "$tmp/output.cpp" "$tmp/output"; rmdir "$tmp"; }
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
head -c ${src.length} > "$tmp/output.cpp"
test "$(shasum -a 256 "$tmp/output.cpp" | cut -d" " -f1)" = ${hash}
${program}`
 const peer=worker('ssh',['-T','-o','StrictHostKeyChecking=yes','-o','ConnectTimeout=8','-o','ServerAliveInterval=3','-o','ServerAliveCountMax=2',host,
    "sh -c '"+setup.replaceAll("'","'\\''")+"'"],label)
 peer.send(src)
 return peer
}

export function macOutput(host){
 const src=Buffer.from(source('output.cpp').replace('#include "render.hpp"',()=>source('render.hpp'))
                     .replace('#include "mac.hpp"',()=>source('mac.hpp')))
 return remote(host,src,`clang++ -std=c++17 -O2 -Wall -Wextra -Werror -framework CoreAudio -framework CoreFoundation "$tmp/output.cpp" -o "$tmp/output"
"$tmp/output"`,'Mac')
}

export function macSender(host,binary){
 return remote(host,readFileSync(binary),`mv "$tmp/output.cpp" "$tmp/output"
chmod 700 "$tmp/output"
"$tmp/output" --desktop-lab`,'MiPlay')
}

export async function loadAudio(peer,pcm,gain){
 if(!(await peer.read(30000)).boot)throw Error(peer.label+' did not start')
 peer.send('pcm '+pcm.length/4+' '+gain+'\n')
 peer.send(pcm)
 const info=await peer.read(20000)
 if(!info.ready)throw Error(peer.label+' has no device clock')
 return info
}
