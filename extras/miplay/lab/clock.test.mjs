import test from 'node:test'
import assert from 'node:assert/strict'
import {estimate,sharedEpoch,arm} from './clock.mjs'
import {signal} from './signal.mjs'

test('queued messages and asymmetric replies do not determine the offset',()=>{
 const samples=[1100,1080,960,80000,32000,70500].map((rtt,i)=>({
  sent:i*100000,received:i*100000+rtt,time:i*100000+(i<3?rtt/2:100)+8200
 }))
 assert.deepEqual(estimate(samples),{offset:8200,rtt:960,spread:0})
 assert.throws(()=>estimate(samples.slice(3)),/Unstable/)
 assert.throws(()=>estimate(samples.slice(0,2)))
})

test('translate the same MiPlay epoch to each local clock with independent trim',async()=>{
 const epoch=sharedEpoch({receivers:[{written:100,epoch:2000001},{written:100,epoch:2000001}]},1000000)
 const calls=[]
 await arm([50000,-60000].map((offset,i)=>({offset,advance:i*12000,
  call:async arg=>{calls.push(arg);return {armed:true}}})),epoch)
 assert.deepEqual(calls,['anchor 1050001','anchor 928001'])
 for(const [epoch,written] of [[1,100],[2000001,10],[2000001,0],[2000001,undefined]]){
  assert.throws(()=>sharedEpoch({receivers:[{written:100,epoch:2000001},{written,epoch}]},0))
 }
})

test('silent mode stays silent, cue channels join the identical decoded timeline',()=>{
 const quiet=signal('silent',5)
 assert.equal(quiet.frames%1024,0)
 assert.ok(!quiet.win.some(Boolean)&&!quiet.mac.some(Boolean))
 const {win,mac}=signal('cues',14,3)
 const span=(a,s,e)=>a.subarray(s*48000*4,e*48000*4)
 assert.ok(span(mac,0,2).some(Boolean)&&!span(win,0,2).some(Boolean))
 assert.ok(!span(mac,2,4).some(Boolean)&&span(win,2,4).some(Boolean))
 assert.ok(!span(mac,4,5).some(Boolean)&&!span(win,4,5).some(Boolean))
 assert.ok(span(mac,6,14).some(Boolean)&&span(win,6,14).equals(span(mac,6,14)))
 assert.throws(()=>signal('beats',15,36))
 assert.throws(()=>signal('cues',7))
})
