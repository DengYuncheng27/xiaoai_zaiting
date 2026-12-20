export function outputIcon(room){
 const bus=room.bus||room.kind||room.output
 if(['airplay','dlna','bluetooth','headphones','hdmi'].includes(bus))return bus
 if(bus==='usb')return 'soundbar'
 if(room.kind)return room.kind==='mac'?'miniMac':'soundbar'
 return room.local?'device':room.members?'whole':room.output==='windows'?'soundbar':room.output==='mac'?'miniMac':'speaker'
}
const paths={
  favorite:'<path d="m12 2.8 2.9 5.9 6.5.95-4.7 4.57 1.1 6.48-5.8-3.06-5.8 3.06 1.1-6.48-4.7-4.57 6.5-.95Z"/>',
  offline:'<circle cx="12" cy="12" r="9"/><path d="M8 12h8"/>',
  devices:'<rect x="2" y="4" width="14" height="11" rx="2"/><path d="M6 19h6m-3-4v4"/><rect x="15" y="10" width="7" height="11" rx="1.8" fill="var(--card)"/>',
  airplay:'<path d="M7 17a8 8 0 1 1 10 0M9 14a4 4 0 1 1 6 0"/><path d="m12 15 5 6H7z"/>',
  dlna:'<path d="M4 11a10 10 0 0 1 10 10M4 16a5 5 0 0 1 5 5M4 21h.1M3 7V4h18v15h-3"/>',
  bluetooth:'<path d="m6 7 12 10-6 5V2l6 5L6 17"/>',
  headphones:'<path d="M3 16v-4a9 9 0 0 1 18 0v4"/><rect x="3" y="12" width="5" height="8" rx="2"/><rect x="16" y="12" width="5" height="8" rx="2"/>',
  hdmi:'<rect x="2" y="4" width="20" height="14" rx="2"/><path d="M8 21h8m-4-3v3"/>',
  soundbar:'<rect x="2" y="7" width="20" height="10" rx="3"/><circle cx="7" cy="12" r="2"/><circle cx="17" cy="12" r="2"/><path d="M11.6 12h.8"/>',
  miniMac:'<rect x="3" y="5" width="18" height="14" rx="4"/><path d="M7 14h2m2 0h2m4 0h.2M6 19h12"/>',
  whole:'<rect x="2" y="4" width="8" height="16" rx="3"/><rect x="14" y="4" width="8" height="16" rx="3"/><circle cx="6" cy="14" r="1.7"/><circle cx="18" cy="14" r="1.7"/><path d="M5.6 8h.8m11.2 0h.8"/>',
  saveSong:'<path d="M12 20.6C9.3 18.3 2.4 14.2 2.4 8.8a5 5 0 0 1 9.6-2 5 5 0 0 1 9.6 2c0 5.4-6.9 9.5-9.6 11.8Z"/>',
  saveList:'<circle cx="12" cy="12" r="9.4"/><path d="M12 7.6v8.8M7.6 12h8.8"/>',
  disc:'<circle cx="12" cy="12" r="9.5"/><circle cx="12" cy="12" r="3"/><path d="M5.9 12A6.1 6.1 0 0 1 12 5.9M18.1 12a6.1 6.1 0 0 1-6.1 6.1"/>',
  calendar:'<rect x="3" y="4" width="18" height="17" rx="3"/><path d="M8 2v4m8-4v4M3 9h18M8 15l3 2 5-5"/>',
  radio:'<path d="M4 8 18 2"/><rect x="2.5" y="8" width="19" height="13" rx="2.5"/><circle cx="9" cy="14.5" r="3"/><path d="M15 13h3m-3 3h2"/>',
  signal:'<circle cx="12" cy="12" r="1.7" fill="currentColor"/><path d="M7.7 7.8a6 6 0 0 0 0 8.4m8.6 0a6 6 0 0 0 0-8.4M5 5a10 10 0 0 0 0 14m14 0a10 10 0 0 0 0-14"/>',
  moon:'<path d="M20.9 14.5A9.2 9.2 0 0 1 9.5 3.1 9.2 9.2 0 1 0 20.9 14.5Z"/>',
  fill:'<path d="M5 18 18 5M7 5h11v11"/>',
  lyrics:'<path d="M3 5h18M3 10h11M3 15h6M3 20h5M16 18V9l5-1"/><ellipse cx="13.5" cy="18.5" rx="2.5" ry="2"/>',
  comment:'<path d="M6 18h-.5C3.6 18 2 16.5 2 14.5v-8C2 4.5 3.6 3 5.5 3h13C20.4 3 22 4.5 22 6.5v8c0 2-1.6 3.5-3.5 3.5H13l-5 3v-3zM7 9h10M7 13h6"/>',
  order:'<path d="M3 5h18M3 11h18M3 17h16m-4-4 4 4-4 4"/>',
  loop:'<path d="M3 12V9a4 4 0 0 1 4-4h13m-3-3 3 3-3 3M21 12v3a4 4 0 0 1-4 4H4m3 3-3-3 3-3"/>',
  one:'<path d="M3 12V9a4 4 0 0 1 4-4h13m-3-3 3 3-3 3M21 12v3a4 4 0 0 1-4 4H4m3 3-3-3 3-3M10.5 10 13 8.5v7"/>',
  shuffle:'<path d="M3 6h2c6 0 7 12 13 12h3m-3-3 3 3-3 3M3 18h2c2 0 3.5-1.6 5-4m4-5c1-1.6 2.7-3 4-3h3m-3-3 3 3-3 3"/>',
  thumb:'<path d="M3 10h4v11H3zM7 11c4-2 4-5 5-9 3-1 4 3 3 7h4c2 0 3 1 2 4l-2 6c-.4 1.5-1.4 2-3 2H7z"/>',
  contract:'<path d="M9 3v6H3M21 9h-6V3M3 15h6v6M15 21v-6h6"/>',
  expand:'<path d="M4 10V4h6m4 0h6v6M4 14v6h6m4 0h6v-6"/>',
  device:'<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 20h8m-4-3v3"/>',
  sync:'<path d="M20.5 10a8.6 8.6 0 0 0-15-3L3 10m0-6v6h6m-5.5 4a8.6 8.6 0 0 0 15 3l2.5-3m0 6v-6h-6"/>',
  pulse:'<path d="M2 12h4l3-8 5 16 3-8h5"/>',
  speaker:'<rect x="5" y="2" width="14" height="20" rx="5"/><circle cx="12" cy="14.5" r="3.5"/><path d="M11 6.8h2"/>',
  equalizer:'<path d="M3 10v4m4-8v12m5-15v18m5-15v12m4-8v4"/>',
  play:'<path d="M6 4c0-1.2 1.1-1.7 2.2-1.1L21 10.8q1.4 1.1 0 2.4L8.2 21.1Q6 22.3 6 20z" stroke="none" fill="currentColor"/>',
  pause:'<path d="M8 5v14m8-14v14" stroke-width="4.7"/>',
  next:'<path d="M5 5.6q0-1.4 1.3-.8l10 6.3q1.2.9 0 1.8l-10 6.3q-1.3.6-1.3-.8zM18.6 4.4Q20 4.4 20 6v12q0 1.6-1.4 1.6T17.2 18V6q0-1.6 1.4-1.6" stroke="none" fill="currentColor"/>',
  queue:'<path d="M3 5h18M3 11h10M3 17h7"/><path d="M16 10.5l6 4.5-6 4.5z" fill="currentColor" stroke-linejoin="round"/>',
  add:'<path d="M3 5h18M3 11h9M3 17h7m8-5v9m-4.5-4.5h9"/>',
  volume:'<path d="M3 9h4l5-4v14l-5-4H3zM16 9q3 3 0 6M19 5q6 7 0 14"/>',
  mute:'<path d="M3 9h4l5-4v14l-5-4H3zM17 10l5 5m0-5-5 5"/>',
  heart:'<path d="M12 21C8 18 2 14 2 8.8 2 3 9 2 12 6c3-4 10-3 10 2.8C22 14 16 18 12 21Z" fill="currentColor" stroke="none"/>',
  lists:'<path d="M4 4h11M4 9h8M4 14h5m7 3V7l5 1.8"/><ellipse cx="13" cy="17" rx="3" ry="2.6"/>',
  clock:'<path d="M3.5 9A9 9 0 1 1 4 16M3 4v5h5M12 7v5l3 2"/>',
  search:'<circle cx="10.5" cy="10.5" r="7.5"/><path d="m16.1 16.1 5 5"/>',
  down:'<path d="m6 9 6 6 6-6"/>',
  right:'<path d="m9 6 6 6-6 6"/>',
  up:'<path d="M5 11l7-7 7 7M12 4v16"/>',
  more:'<path d="M5 12h.01M12 12h.01M19 12h.01" stroke-width="3.5"/>',
  pin:'<path d="m16 3 5 5-5 3-2 6-7-7 6-2zM10.5 13.5 4 20"/>',
  hide:'<path d="M3 3l18 18M9 5q7-2 13 7l-3 4M6 6l-4 6q7 10 15 6M9 9a4 4 0 0 0 6 6"/>',
  trash:'<path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7"/>',
  check:'<path d="m4 12 5 5L20 6"/>',
  stop:'<rect x="5" y="5" width="14" height="14" rx="3"/>',
  speech:'<path d="M7 19l-3 2v-6Q.2 4 12 3q9.5-.2 9.5 8T12 19H7zM8 11v1m4-4v6m4-4v2"/>',
  person:'<circle cx="12" cy="8.5" r="4"/><path d="M4 20q.5-6 8-6t8 6"/>',
  close:'<path d="m6 6 12 12M6 18 18 6"/>',
  settings:'<path d="M3 7h5m4 0h9M3 17h10m4 0h4"/><circle cx="10" cy="7" r="2.4"/><circle cx="15" cy="17" r="2.4"/>',
  note:'<path d="M9 17V5l11-2v12M9 8l11-2"/><ellipse cx="6" cy="17" rx="3" ry="2.5"/><ellipse cx="17" cy="15" rx="3" ry="2.5"/>'
}
export function icon(name,size=21){
 const p=name==='previous'?'<g transform="rotate(180 12 12)">'+paths.next+'</g>':paths[name]
 return '<svg aria-hidden="true" width="'+size+'" height="'+size+'" viewBox="0 0 24 24" stroke="currentColor" fill="none" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">'+p+'</svg>'
}
