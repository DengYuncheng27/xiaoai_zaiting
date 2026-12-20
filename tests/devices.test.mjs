import {test} from 'node:test'
import assert from 'node:assert/strict'
import {initialDevice,connectionHelp,deviceFavorites,deviceHint,deviceSections,deviceState} from '../web/devices.js'

const current={id:'selected',voice:true,listening:'ready'}
const player={playing:true,current:{song:{title:'晚风'}}}
const active={id:'active',player}
const saved={id:'saved',output:'mac',bus:'builtin'}
const other={id:'other',local:true}
const lost={id:'lost',player,output:'windows',bus:'bluetooth',computer:'书房电脑',offline:true}
const rooms=[other,saved,lost,current,active]
const stars=new Set(['saved','lost','active','selected','removed'])

test('selection, independent playback and favorites appear once each',()=>{
 assert.deepEqual(deviceSections(rooms,current.id,stars),{
  current:[current],active:[active],favorites:[saved],other:[other],offline:[lost]
 })
 const both=deviceSections(rooms,active.id,stars)
 assert.deepEqual(both.current,[active])
 assert.deepEqual(both.active,[])
 assert.equal(deviceHint(both.current[0]),'正在播放 · 晚风')
 assert.deepEqual(both.favorites,[saved,current])
 assert.deepEqual(deviceSections(rooms,current.id,new Set()).other,[other,saved])
})
test('an offline selection stays put and reconnecting restores its star',()=>{
 const offline=deviceSections(rooms,lost.id,stars)
 assert.deepEqual(offline.current,[lost])
 assert.deepEqual(offline.offline,[])
 assert.equal(deviceState(lost),'offline')
 assert.match(connectionHelp(lost),/书房电脑.*蓝牙/)
 assert.match(connectionHelp({output:'airplay'}),/同一局域网/)
 assert.match(connectionHelp({output:'windows',bus:'usb'}),/USB/)
 const live={...lost,offline:false,player:{}}
 assert.deepEqual(deviceSections([live],current.id,stars).favorites,[live])
})
test('voice availability, buffering, connection loss and active playback are distinct',()=>{
 const voice={...current,listening:'offline'}
 assert.equal(deviceState(voice),'idle')
 assert.equal(deviceHint(voice),'小爱连接中断')
 assert.equal(deviceState({...voice,player}),'playing')
 assert.equal(deviceState(active,false),'unknown')
 assert.equal(deviceState({...other,player},false),'playing')
 const pending={...other,player:{...player,buffering:true}}
 assert.equal(deviceState(pending),'buffering')
 assert.match(deviceHint(pending),/缓冲中/)
 assert.doesNotMatch(deviceHint(lost),/正在播放/)
 const group={id:'group-test',members:['a','b'],player}
 assert.match(deviceHint(group),/2 台.*正在播放.*晚风/)
 assert.match(deviceHint({...group,levels:{a:0}}),/1\/2 台.*正在播放/)
 assert.equal(deviceSections([group],current.id,new Set([group.id])).active.length,1)
})
test('stars only persist stable IDs per member and tolerate bad preferences',()=>{
 const original=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
 const values=new Map()
 Object.defineProperty(globalThis,'localStorage',{configurable:true,value:{
  getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)
 }})
 try{
  const user=deviceFavorites('user'),guest=deviceFavorites('guest')
  values.set(user.key,'not JSON')
  assert.equal(user.read().size,0)
  values.set(user.key,'{"ids":1}')
  assert.equal(user.read().size,0)
  user.set('living',true)
  user.set('local',true)
  const tab=deviceFavorites('user')
  assert.deepEqual([...tab.read()],['living','local'])
  assert.equal(guest.read().size,0)
  tab.set('living',false)
  assert.deepEqual([...user.read()],['local'])
 }finally{
  if(original)Object.defineProperty(globalThis,'localStorage',original)
  else delete globalThis.localStorage
 }
})

test('opening prefers available default, playing, last, then first available',()=>{
 assert.equal(initialDevice(rooms,'saved','selected'),saved)
 assert.equal(initialDevice(rooms,'lost','selected'),active)
 assert.equal(initialDevice(rooms,'missing','selected'),active)
 assert.equal(initialDevice([lost,saved,current,other],'','selected'),current)
 assert.equal(initialDevice([lost,saved,current,other],'','lost'),saved)
 assert.equal(initialDevice([lost,other],'lost',''),other)
 const group={id:'group',members:['saved']}
 assert.equal(initialDevice([active,group],'saved',''),group)
 assert.equal(initialDevice([active,{...current,player}],'','selected').id,current.id)
})
