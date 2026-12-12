import {test} from 'node:test'
import assert from 'node:assert/strict'
import {time,clock,canSkip,voiceLabel,playbackText} from '../web/format.js'
const idle={current:{song:{duration:230000}},position:131000,next:0}
test('speaker progress respects pause and duration',()=>{
 assert.equal(time(131000),'2:11')
 assert.equal(clock(idle,1000),131000)
 assert.equal(clock({...idle,playing:true},2000),133000)
 assert.equal(clock({...idle,playing:true},999999),230000)
 assert.equal(time(-1000),'0:00')
})
test('single point requests can have a daily continuation',()=>{
 assert.equal(canSkip({...idle,dailyAfter:true}),true)
 assert.equal(canSkip({...idle,dailyAfter:false}),false)
 assert.equal(canSkip({...idle,next:2}),true)
})
test('pending is not reported as playing',()=>{
 assert.equal(playbackText(idle),'等待点歌')
 assert.equal(playbackText({...idle,playing:true},'seek'),'正在跳转')
})
test('voice label reports speaker takeover separately',()=>{
 assert.equal(voiceLabel({output:'windows'}),'Windows · 有线音响')
 assert.equal(voiceLabel({output:'mac'}),'Mac · 内置扬声器')
 assert.equal(voiceLabel({output:'windows',offline:true}),'Windows · 已离线')
 assert.equal(voiceLabel({members:['a','out-mac']}),'2 台音箱 · 同步播放')
 assert.equal(voiceLabel({voice:false},false),'小爱未接入')
 assert.equal(voiceLabel({voice:true,listening:'ready'},false),'小爱已接入')
})
