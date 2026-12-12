// Ship only the committed build inputs. The Mac owns its .env, volume and
// SSH credentials. A plain invocation prints usage without connecting.
import {spawnSync} from 'node:child_process'
import {createHash} from 'node:crypto'
import {copyFileSync,mkdtempSync,readFileSync,rmSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'

const repo=fileURLToPath(new URL('../',import.meta.url))
const [action,host=process.env.ZAITING_SSH,...extra]=process.argv.slice(2)
const validHost=/^(?:[\w.-]+@)?[\w][\w.-]*$/
if(!['pack','status','stage','activate','rollback'].includes(action)||extra.length||
   (action!=='pack'&&(!host||host.startsWith('-')||!validHost.test(host)))){
 console.error('Usage: node tools/mac.mjs pack | (status|stage|activate|rollback) [user@host or SSH alias]')
 process.exit(2)
}
function run(cmd,args,{cwd=repo,input,quiet=false}={}){
 const r=spawnSync(cmd,args,{cwd,windowsHide:true,input,stdio:[input?'pipe':'inherit',quiet?'pipe':'inherit','inherit'],maxBuffer:32*1024*1024})
 if(r.error)throw r.error
 if(r.status!==0)throw Error(cmd+' failed ('+r.status+')')
 return r.stdout
}
const git=(...args)=>run('git',args,{quiet:true}).toString().trim()
const rev=git('rev-parse','HEAD')
const includeSender=process.env.ZAITING_STAGE_MIPLAY==='1'
const installSender=action==='activate'&&process.env.ZAITING_INSTALL_MIPLAY==='1'
const updateSender=action==='activate'&&process.env.ZAITING_UPDATE_MIPLAY==='1'
if(installSender&&updateSender)throw Error('Choose either a new MiPlay installation or an update')
const expectedBase=action==='stage'?process.env.ZAITING_STAGE_BASE||'':''
if(expectedBase){
 if(!/^[a-f0-9]{40}$/.test(expectedBase))throw Error('Use the full deployed Git revision for ZAITING_STAGE_BASE')
 git('merge-base','--is-ancestor',expectedBase,rev)
}
if(['pack','stage','activate'].includes(action)&&git('status','--porcelain')){
 throw Error('Commit changes in the release worktree first. Only committed sources are shipped.')
}
function pack(){
 const tmp=mkdtempSync(join(tmpdir(),'zaiting-build-'))
 try{
  const files=['.dockerignore','Dockerfile','compose.yaml','LICENSES','go.mod','go.sum','main.go','internal','web']
  if(includeSender)files.push('extras/miplay')
  const archive=run('git',['archive','--format=tar',rev,'--',...files],{quiet:true})
  run('tar',['-xf','-'],{cwd:tmp,input:archive})
  run('go',['mod','vendor'],{cwd:tmp})
  run('go',['test','-mod=vendor','./...'],{cwd:tmp})
  if(includeSender){
   // Build from the same Git archive as the Go image. Leave all other Cargo
   // outputs outside the payload, including the dependency build cache.
   const target='aarch64-apple-darwin'
   const build=join(tmp,'sender-build')
   run('cargo',['build','--release','--locked','--target',target,'--target-dir',build,'--manifest-path','extras/miplay/Cargo.toml'],{cwd:tmp})
   copyFileSync(join(build,target,'release','zaiting-miplay'),join(tmp,'extras','miplay','zaiting-miplay'))
  }
  return run('tar',['-czf','-',...files,'vendor'],{cwd:tmp,quiet:true})
 }finally{rmSync(tmp,{recursive:true,force:true})}
}
const payload=action==='pack'||action==='stage'?pack():undefined
const hash=payload?createHash('sha256').update(payload).digest('hex'):'none'
if(payload)console.log('commit',rev,'bytes',payload.length,'sha256',hash)
if(action!=='pack'){
 // Windows OpenSSH may truncate long remote command lines. Read exactly the
 // script bytes first, keeping the optional binary tarball on the same pipe.
 const script=Buffer.from(readFileSync(new URL('mac-release.sh',import.meta.url),'utf8').replaceAll('\r\n','\n').trimEnd())
 const sha=createHash('sha256').update(script).digest('hex')
 const quote=value=>"'"+value.replaceAll("'","'\\''")+"'"
 const readScript=`set -eu
script=$(dd bs=1 count=${script.length} 2>/dev/null)
actual=$(printf '%s' "$script" | shasum -a 256 | awk '{print $1}')
[ "$actual" = "${sha}" ] || { echo 'Release script checksum mismatch' >&2; exit 1; }
exec sh -c "$script" zaiting "$@"`
 const remote='sh -c '+quote(readScript)+' zaiting '+action+' '+rev+' '+hash+' '+quote(expectedBase)+' '+(installSender?'install':updateSender?'update':'normal')
 run('ssh',['-T','-o','StrictHostKeyChecking=yes','-o','ConnectTimeout=10',host,remote],{input:payload?Buffer.concat([script,payload]):script})
}
