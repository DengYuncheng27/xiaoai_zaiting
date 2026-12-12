// SPDX-License-Identifier: AGPL-3.0-only
// Run with Node from a checkout after installing the pinned dev dependencies.
// Only the DOM lyrics player is shipped. No remote imports or background engine.
import {createRequire} from 'node:module'
import {readFileSync,writeFileSync,existsSync} from 'node:fs'
import {fileURLToPath} from 'node:url'
import {dirname,join,basename} from 'node:path'

const require=createRequire(import.meta.url)
const buildDir=dirname(fileURLToPath(import.meta.url))
const pkg=JSON.parse(readFileSync(join(buildDir,'../../package.json'))).devDependencies
const esbuild=require('esbuild')
if(esbuild.version!==pkg.esbuild)throw Error('Install the pinned esbuild version')
const name='@applemusic-like-lyrics/core'
const core=dirname(require.resolve(name))
const text=file=>readFileSync(file,'utf8').replace(/\r\n/g,'\n')
const write=(name,data)=>writeFileSync(join(buildDir,name),data)
const licenses=[]
for(const dep of [name,'bezier-easing','@ungap/structured-clone','gl-matrix']){
 let root=dirname(require.resolve(dep,{paths:[core]}))
 while(basename(root)!==dep.split('/').at(-1)&&dirname(root)!==root)root=dirname(root)
 const info=JSON.parse(text(join(root,'package.json')))
 if(info.version!==pkg[dep])throw Error('Unexpected version of '+dep)
 const file=join(root,existsSync(join(root,'LICENSE'))?'LICENSE':'LICENSE.md')
 licenses.push(dep+' '+info.version+' ('+info.license+')\n\n'+text(file).trim())
}
const out=await esbuild.build({
 stdin:{contents:'export {LyricPlayer,LayoutReason,LayoutReasonStrategyMap} from "@applemusic-like-lyrics/core"',resolveDir:core},
 bundle:true,format:'esm',write:false,minify:true,metafile:true,sourcemap:'external',outfile:'core.js',
 define:{'process.env.NODE_ENV':'"production"'},
 banner:{js:'/*! AMLL Core '+pkg[name]+' · AGPL-3.0-only · modified 2026-12-12: 4 s cue-based interludes, deferred resize · see LICENSE.txt and source.html */'},
 // Pixi peer dependencies belong to the unused, optional background renderer.
 plugins:[{name:'lyrics-only',setup(b){
  b.onResolve({filter:/^@pixi\//},a=>({path:a.path,external:true,sideEffects:false}))
  // Match the accessible player. The gap must come from a real end cue.
  b.onLoad({filter:/amll-core\.mjs$/},a=>{
   let source=text(a.path)
   // A seek into a pause should show elapsed dots, not restart their entrance.
   const changes=[
    ['MIN_INTERLUDE_GAP = Duration.fromMillis(7e3)','MIN_INTERLUDE_GAP = Duration.fromMillis(4e3)'],
    ['this.anchorTime = this.currentTime;','this.anchorTime = startTime;'],
    // WebKit: avoid writing to observed nodes during ResizeObserver delivery.
    ['resizeObserver = new ResizeObserver(((entries) => {',
     'resizeObserver = new ResizeObserver(((entries) => { requestAnimationFrame(() => { if (!this.element.isConnected) return;'],
    ['if (shouldRebuildPlayerStyle) this.onResize();','if (shouldRebuildPlayerStyle) this.onResize(); })']
   ]
   for(const [from,to] of changes){
    if(source.split(from).length!==2)throw Error('Review upstream change: '+from)
    source=source.replace(from,to)
   }
   return {contents:source}
  })
  // The npm package references an absent .ts source. Keep the actual ESM input.
  b.onLoad({filter:/[\\/]gl-matrix[\\/]dist[\\/]esm[\\/].*\.js$/},a=>({
   contents:text(a.path).replace(/^\/\/# sourceMappingURL=.*$/gm,'')
  }))
 }}]
})
if(out.metafile.outputs['core.js'].imports.length)throw Error('Unexpected external import')
const map=JSON.parse(out.outputFiles.find(f=>f.path.endsWith('.map')).text)
map.sources=map.sources.map(file=>file.split('node_modules/').at(-1))
if(map.sources.some(s=>s.includes('..')||s.includes(':'))||map.sourcesContent.some(s=>!s))throw Error('Check sources')
write('core.js.map',JSON.stringify(map)+'\n')
write('core.js',out.outputFiles.find(f=>f.path.endsWith('.js')).text+'//# sourceMappingURL=core.js.map\n')
write('core.css',text(join(core,'style.css')))
write('LICENSE.txt',licenses.join('\n\n----------------------------------------\n\n')+'\n')
