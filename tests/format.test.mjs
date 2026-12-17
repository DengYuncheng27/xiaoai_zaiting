import {test} from 'node:test'
import assert from 'node:assert/strict'
import {time,clock,canSkip,voiceLabel,playbackText,outputLabel,reconnectBluetooth} from '../web/format.js'
const idle={current:{song:{duration:230000}},position:131000,next:0}
test('the same speaker keeps distinct USB and Bluetooth routes when disconnected',()=>{
 const d={name:'音箱',kind:'windows',bus:'bluetooth',online:false}
 assert.equal(outputLabel(d),'Windows · 蓝牙已离线')
 assert.equal(outputLabel({...d,bus:'usb'}),'Windows · USB 已离线')
 assert.equal(outputLabel({...d,online:true}),'Windows · 蓝牙')
 const room={output:'mac',bus:'bluetooth',computer:'书房电脑',offline:true}
 assert.equal(voiceLabel(room),'书房电脑 · 蓝牙已离线')
 assert.match(reconnectBluetooth(room),/书房电脑/)
 assert.match(reconnectBluetooth(d),/Windows/)
})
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
test('only show playback notices that add to the transport controls',()=>{
 assert.equal(playbackText(idle),'')
 assert.equal(playbackText({...idle,current:{song:{id:1}}}),'')
 const playing={...idle,playing:true}
 assert.equal(playbackText(playing),'')
 assert.equal(playbackText(playing,'volume'),'')
 assert.equal(playbackText(playing,'seek'),'正在跳转')
 assert.equal(playbackText({...playing,finish:true}),'播完这首就停')
 assert.equal(playbackText({...playing,finish:true,buffering:true}),'缓冲中')
 assert.equal(playbackText({...idle,ended:true}),'播放结束')
})
test('voice label reports speaker takeover separately',()=>{
 assert.equal(voiceLabel({output:'windows'}),'Windows · 有线音响')
 assert.equal(voiceLabel({output:'mac'}),'Mac · 内置扬声器')
 assert.equal(voiceLabel({output:'windows',offline:true}),'Windows · 已离线')
 assert.equal(voiceLabel({members:['a','out-mac']}),'2 台音箱 · 同步播放')
 assert.equal(voiceLabel({voice:false},false),'小爱未接入')
 assert.equal(voiceLabel({voice:true,listening:'ready'},false),'小爱已接入')
})
