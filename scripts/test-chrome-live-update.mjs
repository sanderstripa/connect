import {chromium} from '../frontend/node_modules/playwright/index.mjs';
import fs from 'node:fs/promises';
import path from 'node:path';
import {spawn} from 'node:child_process';
const [extension, data, oldVersion, newVersion] = process.argv.slice(2);
const profile=path.join(data,'chrome-profile');
await fs.mkdir(profile,{recursive:true});
// Launch a normal Chromium process. Do not leave a DevTools debugger
// attached to the worker while it reloads: that changes MV3 lifetime.
const chrome=spawn(chromium.executablePath(),[
  '--user-data-dir='+profile,'--remote-debugging-port=0',
  '--disable-extensions-except='+extension,'--load-extension='+extension,
  '--no-first-run','--no-default-browser-check','chrome://extensions/'
],{stdio:['ignore','ignore','pipe'],windowsHide:false});
chrome.stderr.on('data',data=>{if(/extension|native messaging/i.test(String(data)))process.stderr.write(data);});
let quitting=false;
const quit=new Promise(resolve=>{
  process.stdin.resume();
  const stop=()=>{quitting=true;resolve();};
  process.stdin.once('data',stop);
  process.stdin.once('end',stop);
});
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let port;
const until=Date.now()+60000;
while(Date.now()<until){
  try{port=Number((await fs.readFile(path.join(profile,'DevToolsActivePort'),'utf8')).split(/\r?\n/)[0]);if(port)break;}catch{}
  if(chrome.exitCode!==null)throw new Error('Chromium exited before startup: '+chrome.exitCode);
  await sleep(200);
}
if(!port)throw new Error('Chromium DevToolsActivePort missing');
const cdp=async (target,expression)=>{
  const socket=new WebSocket(target.webSocketDebuggerUrl);
  const connect=new Promise((resolve,reject)=>{
    socket.addEventListener('open',resolve,{once:true});
    socket.addEventListener('error',reject,{once:true});
  });
  const result=new Promise((resolve,reject)=>{
    socket.addEventListener('message',event=>{
      const response=JSON.parse(event.data);
      if(response.id!==1)return;
      if(response.error||response.result?.exceptionDetails)reject(new Error(JSON.stringify(response.error||response.result.exceptionDetails)));
      else resolve(response.result?.result?.value);
    });
    socket.addEventListener('close',()=>reject(new Error('worker debugger closed')),{once:true});
  });
  try{
    await connect;
    socket.send(JSON.stringify({id:1,method:'Runtime.evaluate',params:{expression,awaitPromise:true,returnByValue:true}}));
    return await Promise.race([result,sleep(3000).then(()=>{throw new Error('worker evaluation timed out');})]);
  }finally{socket.close();}
};
const targets=()=>fetch('http://127.0.0.1:'+port+'/json/list').then(r=>r.json()).catch(()=>[]);
// Chrome 134+ disables command-line-loaded extensions when runtime.reload()
// is called outside developer mode. Match the user's actual Load unpacked
// installation, which requires developer mode. Only this disposable profile
// is changed; never enable developer mode in the production updater.
let management;
for(let attempts=0;attempts<40;attempts++){
  management=(await targets()).find(t=>t.type==='page'&&t.url.startsWith('chrome://extensions'));
  if(management){
    try{
      const enabled=await cdp(management,`(async()=>{
        await chrome.developerPrivate.updateProfileConfiguration({inDeveloperMode:true});
        return (await chrome.developerPrivate.getProfileConfiguration()).inDeveloperMode;
      })()`);
      if(enabled)break;
    }catch{}
  }
  management=null;await sleep(250);
}
if(!management)throw new Error('Disposable browser developer mode was not enabled');
console.log('Disposable Chrome profile matches Load unpacked developer mode');
const worker=async version=>{
  const deadline=Date.now()+45000;
  while(Date.now()<deadline){
    const list=await targets();
    for(const target of list){
      if(target.type!=='service_worker'||!target.url.endsWith('/background.js'))continue;
      try{
        const actual=await cdp(target,'chrome.runtime.getManifest().version');
        if(actual===version)return target;
      }catch{}
    }
    await sleep(250);
  }
  throw new Error('Chromium worker did not load '+version);
};
try{
  const old=await worker(oldVersion);
  await cdp(old,'(async()=>{await chrome.storage.local.set({connectCIData:"preserve"});await ensureUpdatePeer();return true;})()');
  console.log('Old Chrome worker initialized; DevTools detached');
  // The actual updater must complete and independently acknowledge the new
  // worker BEFORE we attach CDP to it to inspect preserved extension data.
  let verify=false;
  await Promise.race([quit,(async()=>{
    while(!quitting){
      try{await fs.stat(path.join(data,'chrome-verify-request'));verify=true;return;}catch{}
      await sleep(250);
    }
  })()]);
  if(verify){
    const updated=await worker(newVersion);
    const sentinel=await cdp(updated,'(async()=> (await chrome.storage.local.get("connectCIData")).connectCIData)()');
    if(sentinel!=='preserve')throw new Error('Chrome extension storage changed');
    await fs.writeFile(path.join(data,'chrome-confirmed'),'ok');
    console.log('New Chrome worker and retained storage independently confirmed');
    await quit;
  }else{
    try{console.log('Chrome extension diagnostic:',await cdp(management,`(async()=> (await chrome.developerPrivate.getExtensionsInfo({includeDisabled:true,includeTerminated:true})).filter(x=>x.id==='gmhibjohmhkchkongeibochdfidjiiic').map(x=>({version:x.version,state:x.state,disableReasons:x.disableReasons,runtimeErrors:x.runtimeErrors,manifestErrors:x.manifestErrors})))()`));}catch(e){console.log('Chrome diagnostic unavailable:',e.message);}
  }
}finally{
  // Shut down only the browser process created by this isolated test.
  if(chrome.exitCode===null){
    try{
      const browserTarget=await fetch('http://127.0.0.1:'+port+'/json/version').then(r=>r.json());
      const socket=new WebSocket(browserTarget.webSocketDebuggerUrl);
      await new Promise(resolve=>{socket.addEventListener('open',resolve,{once:true});socket.addEventListener('error',resolve,{once:true});});
      if(socket.readyState===WebSocket.OPEN)socket.send(JSON.stringify({id:1,method:'Browser.close'}));
      socket.close();
    }catch{}
    await Promise.race([new Promise(r=>chrome.once('exit',r)),sleep(5000)]);
    if(chrome.exitCode===null)chrome.kill();
  }
}
