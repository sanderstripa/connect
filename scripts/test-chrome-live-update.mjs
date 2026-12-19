import {chromium} from '../frontend/node_modules/playwright/index.mjs';
import fs from 'node:fs/promises';
import path from 'node:path';
import {spawn} from 'node:child_process';
const [extension, data, oldVersion, newVersion] = process.argv.slice(2);
const profile=path.join(data,'chrome-profile');
const extensionID='gmhibjohmhkchkongeibochdfidjiiic';
await fs.mkdir(path.join(profile,'Default'),{recursive:true});
// Only the disposable browser uses the official CDP unpacked installer.
// Unlike --load-extension, this actually installs the unpacked extension
// into the profile, as the normal Load unpacked UI does.
await fs.writeFile(path.join(profile,'Default','Preferences'),JSON.stringify({extensions:{ui:{developer_mode:true}}}),{flag:'wx'});
const chrome=spawn(chromium.executablePath(),[
  '--user-data-dir='+profile,'--remote-debugging-pipe','--enable-unsafe-extension-debugging',
  '--no-first-run','--no-default-browser-check','--enable-logging=stderr','about:blank'
],{stdio:['ignore','ignore','pipe','pipe','pipe'],windowsHide:false});
chrome.stderr.on('data',data=>{if(/extension|native messaging/i.test(String(data)))process.stderr.write(data);});
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let quitting=false;
const quit=new Promise(resolve=>{
  process.stdin.resume();
  const stop=()=>{quitting=true;resolve();};
  process.stdin.once('data',stop);
  process.stdin.once('end',stop);
});
let seq=0,buffer='',pending=new Map();
chrome.stdio[4].setEncoding('utf8');
chrome.stdio[4].on('data',chunk=>{
  buffer+=chunk;
  let index;
  while((index=buffer.indexOf('\0'))!==-1){
    const raw=buffer.slice(0,index);buffer=buffer.slice(index+1);
    if(!raw)continue;
    const message=JSON.parse(raw);
    const p=pending.get(message.id);
    if(!p)continue;
    pending.delete(message.id);clearTimeout(p.timer);
    if(message.error)p.reject(new Error(JSON.stringify(message.error)));else p.resolve(message.result);
  }
});
chrome.on('exit',code=>{
  for(const p of pending.values()){clearTimeout(p.timer);p.reject(new Error('Chrome exited: '+code));}
  pending.clear();
});
const command=(method,params={},sessionId,timeout=5000)=>new Promise((resolve,reject)=>{
  const id=++seq,timer=setTimeout(()=>{pending.delete(id);reject(new Error(method+' timed out'));},timeout);
  pending.set(id,{resolve,reject,timer});
  chrome.stdio[3].write(JSON.stringify({id,method,params,...(sessionId?{sessionId}:{})})+'\0',e=>{
    if(e){clearTimeout(timer);pending.delete(id);reject(e);}
  });
});
const targets=async()=> (await command('Target.getTargets')).targetInfos;
const evaluate=async(targetId,expression)=>{
  const {sessionId}=await command('Target.attachToTarget',{targetId,flatten:true});
  try{
    const r=await command('Runtime.evaluate',{expression,awaitPromise:true,returnByValue:true},sessionId);
    if(r.exceptionDetails)throw new Error(JSON.stringify(r.exceptionDetails));
    return r.result.value;
  }finally{await command('Target.detachFromTarget',{sessionId}).catch(()=>{});}
};
const worker=async version=>{
  const deadline=Date.now()+45000;
  while(Date.now()<deadline){
    for(const target of await targets()){
      if(target.type!=='service_worker'||!target.url.endsWith('/background.js'))continue;
      try{if(await evaluate(target.targetId,'chrome.runtime.getManifest().version')===version)return target.targetId;}catch{}
    }
    await sleep(250);
  }
  throw new Error('Chromium worker did not load '+version);
};
let management;
const diagnostic=async()=>{
  try{
    const entries=(await command('Extensions.getExtensions')).extensions;
    const diskVersion=await fs.readFile(path.join(extension,'manifest.json'),'utf8').then(raw=>JSON.parse(raw).version).catch(e=>e.message);
    let prefs={};
    for(const name of ['Preferences','Secure Preferences']){try{const p=JSON.parse(await fs.readFile(path.join(profile,'Default',name),'utf8'));const item=p.extensions?.settings?.[extensionID];prefs[name]={devMode:p.extensions?.ui?.developer_mode,disableReasons:item?.disable_reasons,state:item?.state};}catch{}}
    const details=management?await evaluate(management,`(async()=> (await chrome.developerPrivate.getExtensionsInfo({includeDisabled:true,includeTerminated:true})).filter(x=>x.id==='gmhibjohmhkchkongeibochdfidjiiic').map(x=>({version:x.version,state:x.state,disableReasons:x.disableReasons,runtimeErrors:x.runtimeErrors,manifestErrors:x.manifestErrors})))()`).catch(e=>({error:e.message})):null;
    console.log('Chrome diagnostic:',JSON.stringify({entries,diskVersion,prefs,details,targets:(await targets()).map(t=>({type:t.type,url:t.url}))}));
  }catch(e){console.log('Chrome diagnostic unavailable:',e.message);}
};
try{
  // Explicitly open the real extensions management page in the disposable
  // profile. The seeded preference can be reset by Chrome's secure prefs.
  ({targetId:management}=await command('Target.createTarget',{url:'chrome://extensions/'}));
  let developerMode=false;
  for(let attempt=0;attempt<30&&!developerMode;attempt++){
    try{
      developerMode=await evaluate(management,`(async()=>{
        await chrome.developerPrivate.updateProfileConfiguration({inDeveloperMode:true});
        return (await chrome.developerPrivate.getProfileConfiguration()).inDeveloperMode;
      })()`);
    }catch(e){if(attempt===29)console.log('Developer mode error:',e.message);}
    if(!developerMode)await sleep(250);
  }
  if(!developerMode)throw new Error('Chrome UI did not confirm developer mode');
  console.log('Chrome UI confirmed developer mode');
  const {id}=await command('Extensions.loadUnpacked',{path:path.resolve(extension)},undefined,30000);
  if(id!==extensionID)throw new Error('Unexpected unpacked extension identity: '+id);
  const old=await worker(oldVersion);
  await evaluate(old,'(async()=>{await chrome.storage.local.set({connectCIData:"preserve"});await ensureUpdatePeer();return true;})()');
  await fs.writeFile(path.join(data,'chrome-fixture-ready'),'ok');
  console.log('Old Chrome worker initialized; DevTools worker session detached');
  // Browser-level diagnostics never attach to, reload, or wake a worker.
  // Wait for the updater to independently acknowledge the new worker first.
  let verify=false,lastDiagnostic=0;
  await Promise.race([quit,(async()=>{
    while(!quitting){
      try{await fs.stat(path.join(data,'chrome-verify-request'));verify=true;return;}catch{}
      if(Date.now()-lastDiagnostic>5000){lastDiagnostic=Date.now();await diagnostic();}
      await sleep(250);
    }
  })()]);
  if(verify){
    const updated=await worker(newVersion);
    const sentinel=await evaluate(updated,'(async()=> (await chrome.storage.local.get("connectCIData")).connectCIData)()');
    if(sentinel!=='preserve')throw new Error('Chrome extension storage changed');
    await fs.writeFile(path.join(data,'chrome-confirmed'),'ok');
    console.log('New Chrome worker and retained storage independently confirmed');
    await quit;
  }else await diagnostic();
}finally{
  if(chrome.exitCode===null){
    await command('Browser.close').catch(()=>{});
    await Promise.race([new Promise(r=>chrome.once('exit',r)),sleep(5000)]);
    if(chrome.exitCode===null)chrome.kill();
  }
}
