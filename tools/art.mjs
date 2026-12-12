// Reproducible local record sleeves for silent demos and missing cover art.
import {writeFileSync, mkdirSync} from 'node:fs'
const dir=new URL('../web/art/',import.meta.url)
mkdirSync(dir,{recursive:true})
const palettes=[
 ['#34749b','#9ad7dc','#ffefbe','#78a380','#376c5c','#17463d','#fff4ca'],
 ['#392962','#be6986','#ffac74','#905671','#443661','#272442','#ffd17b'],
 ['#170f22','#85283f','#ed703f','#75344d','#451d38','#1e1627','#ffd6af'],
 ['#a83e37','#f57349','#ffc581','#ae5550','#683949','#242239','#fff0b7'],
 ['#243754','#7e8aaa','#e8b6b9','#687092','#303953','#141831','#fff6d2'],
 ['#668986','#beccae','#fff1c1','#c69a52','#a0643b','#58352e','#fff3c4'],
 ['#496b88','#84aebb','#e1e6d1','#578e92','#365e70','#192f46','#f6edbe'],
 ['#283c65','#636d9b','#db9d98','#83638a','#514879','#1a1c39','#facdbc']
]
let seed=25
function rand(){seed=(seed*16807)%2147483647;return seed/2147483647}
function waves(n,x,w,y,span,h){
 let p=''
 for(let i=0;i<n;i++){
  const t=rand()
  const len=rand()*(6+w*t/5)
  const X=x+(rand()-.5)*w*(.16+1.1*t)
  p+='M'+Math.round(X-len/2)+' '+Math.round(y+span*t)+'l'+Math.round(len)+' '+h
 }
 return p
}
const dot=(x,y,r,c)=>'<circle cx="'+x+'" cy="'+y+'" r="'+r+'" fill="'+c+'"/>'
const path=(p,c)=>'<path d="'+p+'" fill="'+c+'"/>'
const stroke=(p,c,w,opacity=1)=>'<path d="'+p+'" stroke="'+c+'" stroke-width="'+w+'" opacity="'+opacity+'" stroke-linecap="round" fill="none"/>'
const gradient=(id,...colors)=>'<linearGradient id="'+id+'" x2="0" y2="1">'+colors.map((c,i)=>'<stop offset="'+i/(colors.length-1)+'" stop-color="'+c+'"/>').join('')+'</linearGradient>'
function coast(i){
 const [a,b,c,d,e,f,g]=palettes[i]
 const night=[1,2,4,7].includes(i),x=[178,325,277,329,193,335,307,180][i],y=[142,222,193,246,150,179,140,120][i]
 let defs=gradient('sky',a,b,c)+gradient('sea',c,d,e)+gradient('glow',g,g,c)
 let out=path('M0 0h512v512H0z','url(#sky)')
 if(night){
  for(let j=0;j<65;j++)out+=dot(Math.round(rand()*510),Math.round(rand()*220),rand()>.85?1.25:.68,g)
 }
 out+=dot(x,y,i===3?75:night?42:56,'url(#glow)')
 if(i===0||i===6){
  for(let j=0;j<3;j++){
   const X=260-j*180,Y=105+j*57
   out+='<g opacity=".7" transform="translate('+X+' '+Y+')">'+path('M0 22Q40 20 59 5Q88-33 143-4Q155-22 170-18Q206-59 257-25Q284-23 297 4L390 14Z',g)+'</g>'
  }
 }
 if(i===1||i===7){
  for(let j=0;j<2;j++){
   for(let h=0;h<512;h+=15){
    const roof=320-Math.round(rand()*55+(h<220?rand()*92:25))+j*20
    out+=path('M'+h+' '+roof+'h22V330h-22Z',j===1?e:d)
    if(j===1&&rand()>.45)out+=stroke('M'+(h+4)+' '+(roof+9)+'h2m3 0h2',g,2)
   }
  }
 }
 out+=path('M0 240Q54 236 99 260T176 274T242 295Q281 303 310 299Q344 296 371 278T414 271Q454 249 512 250V390H0Z',d)
 out+=path('M0 277Q79 277 131 310L202 316Q245 321 274 326L389 311L465 278L512 275V365H0Z',e)
 out+=path('M0 323H512V512H0Z','url(#sea)')
 out+=stroke(waves(195,250,600,325,174,0),g,1.3,.21)
 out+=stroke(waves(130,x,118,324,135,0),g,2.5,.7)
 out+=path('M0 307Q35 316 58 318Q111 322 139 340L167 359Q67 373 0 366Z',f)
 out+=path('M512 312Q485 331 456 333L436 338L488 342L420 370L517 384Z',f)
 out+=path('M0 390Q87 391 150 431C271 500 369 402 512 399V512H0Z',f)
 if(i===3||i===4){
  out+=stroke('M58 430L58 160Q65 135 85 136L152 143 M63 429L60 166',f,5)
  out+=path('M134 139h26l10 9h-40Z',f)
  out+=stroke('M1 216L57 199L177 253L245 273 M1 227L60 205L165 256L244 275',f,1.5,.68)
  out+=stroke('M173 455L173 259Q174 253 180 253L199 256M236 456V278Q236 274 244 274L252 276',f,3)
  out+=stroke('M135 149h28M194 258h7M250 277h4',g,3)
 }
 if(i===0||i===5||i===6){
  for(let j=0;j<70;j++){
   const h=Math.round(rand()*512),v=475-Math.round(rand()*(h<130?160:85))
   out+=path('M'+h+' '+v+'l-13 42h5l-11 19h6l-13 22h23v42h6v-42h23l-12-23h5l-12-19h4Z',f)
  }
 }
 out+=stroke('M241 168q8 -2 14 5q6 -8 15 -9M203 147q6 0 10 5q3 -6 10 -6M227 188q4 0 8 4q3 -5 6 -6',f,2.4)
 if(i===2){
  for(const [cx,cy,r] of [[160,202,80],[291,282,68],[392,139,46],[180,376,24],[342,70,16]]){
   out+='<g opacity=".58">'+dot(cx,cy,r,'url(#sky)')+stroke('M'+(cx-r*.8)+' '+(cy-r*.4)+'q'+r*.2+' -'+r*.37+' '+r*.63+' -'+r*.5,g,4)+'</g>'
  }
 }
 const svg='<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512"><defs>'+defs+'<filter id="grain"><feTurbulence type="fractalNoise" baseFrequency=".75" numOctaves="3" stitchTiles="stitch"/></filter></defs>'+out+'<path d="M0 0h512v512H0Z" filter="url(#grain)" opacity=".16"/></svg>'
 writeFileSync(new URL(i+'.svg',dir),svg+'\n')
}
palettes.forEach((_,i)=>coast(i))
