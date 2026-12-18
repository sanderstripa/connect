import {chromium} from '../frontend/node_modules/playwright/index.mjs';
import fs from 'node:fs/promises';
import path from 'node:path';
const [extension, data, oldVersion, newVersion] = process.argv.slice(2);
const context = await chromium.launchPersistentContext(path.join(data,'chrome-profile'), {
  channel: 'chromium', headless: false,
  args: ['--disable-extensions-except='+extension, '--load-extension='+extension]
});
const quit = new Promise(resolve => {
  process.stdin.resume();
  process.stdin.once('data', resolve);
  process.stdin.once('end', resolve);
});
try {
  const evaluateBounded=(worker,fn)=>Promise.race([worker.evaluate(fn),new Promise((_,reject)=>setTimeout(()=>reject(new Error('worker evaluation timed out')),2000))]);
  const waitWorker = async version => {
    const until = Date.now()+100000;
    while(Date.now()<until) {
      for(const worker of context.serviceWorkers()) {
        try {
          if(await evaluateBounded(worker,()=>chrome.runtime.getManifest().version)===version) return worker;
        } catch { /* worker may be reloading */ }
      }
      await new Promise(resolve=>setTimeout(resolve,200));
    }
    throw new Error('Chrome worker did not load '+version);
  };
  context.on('serviceworker', worker=>{console.log('Connect worker spawned:',worker.url());worker.on('close',()=>console.log('Connect worker closed:',worker.url()));});
  const old = await waitWorker(oldVersion);
  await old.evaluate(async()=> {
    await chrome.storage.local.set({connectCIData:'preserve'});
    await ensureUpdatePeer();
  });
  const diagnostic=setInterval(async()=>{
    for(const worker of context.serviceWorkers()){
      try { console.log('Connect Chrome update state:',await evaluateBounded(worker,async()=>({version:chrome.runtime.getManifest().version,pending:(await chrome.storage.local.get('connectPendingAppUpdate')).connectPendingAppUpdate,port:!!port,closing,updatePolling}))); }catch(e){console.log('worker query:',e.message);}
    }
  },3000);
  let updated;
  try { updated=await Promise.race([waitWorker(newVersion),quit.then(()=>null)]); }
  finally {clearInterval(diagnostic);}
  if(updated) {
    const sentinel=await updated.evaluate(async()=> (await chrome.storage.local.get('connectCIData')).connectCIData);
    if(sentinel!=='preserve')throw new Error('Chrome extension storage changed');
    await fs.writeFile(path.join(data,'chrome-confirmed'),'ok');
  }
  await quit;
} finally { await context.close(); }
