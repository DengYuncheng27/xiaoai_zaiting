// Ship only the committed build inputs. The Mac owns its .env, volume and
// SSH credentials. A plain invocation prints usage without connecting.
import {spawnSync} from 'node:child_process'
import {createHash} from 'node:crypto'
import {mkdtempSync,readFileSync,rmSync} from 'node:fs'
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
if(['pack','stage','activate'].includes(action)&&git('status','--porcelain')){
 throw Error('Commit changes in the release worktree first. Only committed sources are shipped.')
}
function pack(){
 const tmp=mkdtempSync(join(tmpdir(),'zaiting-build-'))
 try{
  const files=['.dockerignore','Dockerfile','compose.yaml','LICENSES','go.mod','go.sum','main.go','internal','web']
  const archive=run('git',['archive','--format=tar',rev,'--',...files],{quiet:true})
  run('tar',['-xf','-'],{cwd:tmp,input:archive})
  run('go',['mod','vendor'],{cwd:tmp})
  run('go',['test','-mod=vendor','./...'],{cwd:tmp})
  return run('tar',['-czf','-',...files,'vendor'],{cwd:tmp,quiet:true})
 }finally{rmSync(tmp,{recursive:true,force:true})}
}
const payload=action==='pack'||action==='stage'?pack():undefined
const hash=payload?createHash('sha256').update(payload).digest('hex'):'none'
if(payload)console.log('commit',rev,'bytes',payload.length,'sha256',hash)
if(action!=='pack'){
 const script=readFileSync(new URL('mac-release.sh',import.meta.url),'utf8').replaceAll('\r\n','\n')
 const quote=value=>"'"+value.replaceAll("'","'\\''")+"'"
 const remote='sh -c '+quote(script)+' zaiting '+action+' '+rev+' '+hash
 run('ssh',['-T','-o','StrictHostKeyChecking=yes','-o','ConnectTimeout=10',host,remote],{input:payload})
}
