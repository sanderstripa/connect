import { test } from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import fs from 'node:fs';
function harness({failedConnect=false,failedNode='',delay=0,cold=false,savedDesired=false,desktopRunning=false,failProxyClear=false,loadedVersion='1.5.3',initialHostVersion='1.5.3',pendingUpdate=null,versionFailures=0,routingDomains=null}={}){
 const storage={initialized:!cold,desired:savedDesired},local={desired:true,preferences:{theme:'dark'}},changes=[],commands=[],requests=[],listeners={};
 let hostVersion=initialHostVersion,reloads=0;
 if(pendingUpdate)local.connectPendingAppUpdate=pendingUpdate;
 let connected=false,activeNodeId='one',nodes=[{id:'one',name:'Xray',protocol:'xray'},{id:'two',name:'Xray 2',protocol:'xray'}];
 const windows=[{id:1,type:'normal'}];
 const chrome={windows:{async getAll(){return [...windows]},onRemoved:{addListener(fn){listeners.removed=fn}},onCreated:{addListener(fn){listeners.created=fn}}},runtime:{id:'connect-test',lastError:null,getManifest(){return {version:loadedVersion}},async sendNativeMessage(_host,m){requests.push(m);return {ok:true,hostVersion,extensionVersion:m.extensionVersion}},reload(){reloads++},connectNative(){
  const p={disconnect(){p.closed=true;connected=false;p.drop?.()},onMessage:{addListener(fn){p.receive=fn}},onDisconnect:{addListener(fn){p.drop=fn}},postMessage(m){
   commands.push(m.action);requests.push(m);
   setTimeout(()=>{
    if(p.closed)return;
    if(m.action==='update-ack')return;
    if(m.action==='version'&&versionFailures>0){versionFailures--;return;}
    if(m.action==='handoff-ack'){if(!m.handoffError)connected=false;return;}
    if(m.action==='select')activeNodeId=m.nodeId;
    if(m.action==='disconnect')connected=false;
    if(m.action==='delete'){nodes=nodes.filter(n=>n.id!==m.nodeId);if(activeNodeId===m.nodeId)activeNodeId=nodes[0]?.id||'';}
    const failed=m.action==='connect'&&(failedConnect||activeNodeId===failedNode);
    if(m.action==='connect'){connected=!failed;if(connected&&m.confirmed)desktopRunning=false;}
    const routing=routingDomains===null?{}:{routingSyncEnabled:true,routingSyncAvailable:true,routingSyncGeneration:4,routingDomains};
    p.receive({id:m.id,hostVersion,extensionVersion:m.extensionVersion,ok:!failed,error:failed?'offline':'',connected,activeNodeId,port:17991,nodes,desktopRunning,...routing});
   },delay);
  }};listeners.port=p;return p;
 },onMessage:{addListener(fn){listeners.message=fn}},onInstalled:{addListener(){}},onStartup:{addListener(fn){listeners.startup=fn}}},
 storage:{session:{async get(k){return typeof k==='string'?{[k]:storage[k]}:storage},async set(v){Object.assign(storage,v)}},local:{async get(k){return typeof k==='string'?{[k]:local[k]}:local},async set(v){Object.assign(local,v);if(v.view)storage.view=v.view},async remove(keys){for(const k of keys)delete local[k]}}},
 action:{setBadgeText(){},async setPopup(){},async openPopup(){},onClicked:{addListener(fn){listeners.click=fn}}},contextMenus:{onClicked:{addListener(fn){listeners.menu=fn}},removeAll(fn){fn()},create(){}},proxy:{settings:{async get(){return {levelOfControl:'controllable_by_this_extension'}},async set(v){changes.push(['proxy',v])},async clear(v){if(failProxyClear)throw Error('clear failed');changes.push(['clear',v])}},onProxyError:{addListener(fn){listeners.proxyError=fn}}},
 privacy:{network:{webRTCIPHandlingPolicy:{async set(v){changes.push(['webrtc',v])},async clear(v){changes.push(['rtcClear',v])}}}},
 alarms:{onAlarm:{addListener(fn){listeners.alarm=fn}},create(){}}};
 vm.runInContext(fs.readFileSync(new URL('../extension/background.js',import.meta.url),'utf8'),vm.createContext({chrome,setTimeout,clearTimeout,console,URL}));
 return {storage,local,windows,changes,commands,requests,listeners,get reloads(){return reloads},setHostVersion(v){hostVersion=v},send:m=>new Promise(resolve=>listeners.message(typeof m==='string'?{action:m}:m,{id:chrome.runtime.id},resolve))};
}

test('connect scopes proxy to Chrome and disconnect releases both settings',async()=>{
 const h=harness();const result=await h.send('connect');assert.equal(result.connected,true);assert.equal(h.storage.desired,true);
 assert.equal(h.changes[0][0],'proxy');assert.equal(h.changes[0][1].value.rules.singleProxy.port,17991);assert.equal(h.changes[0][1].scope,'regular');
 await h.send('disconnect');assert.equal(h.storage.desired,false);assert.equal(h.changes.at(-2)[0],'clear');assert.equal(h.changes.at(-1)[0],'rtcClear');assert.deepEqual(h.commands,['status','connect','disconnect']);
});
test('failed connection keeps blocking proxy until explicit disconnect',async()=>{
 const h=harness({failedConnect:true});const result=await h.send('connect');assert.equal(result.ok,false);assert.equal(result.connected,false);assert.equal(h.storage.desired,true);assert.equal(h.changes.filter(v=>v[0]==='clear').length,0);
 await h.send('disconnect');assert.equal(h.storage.desired,false);
});
test('unexpected native disconnect reports failure without releasing proxy',async()=>{
 const h=harness();await h.send('connect');h.listeners.port.drop();await new Promise(r=>setTimeout(r,10));assert.equal(h.storage.view.connected,false);assert.equal(h.storage.desired,true);assert.equal(h.changes.filter(v=>v[0]==='clear').length,0);
});
test('activate starts chosen profile directly and switches exclusively without releasing proxy',async()=>{
 const h=harness();let r=await h.send({action:'activate',nodeId:'two'});assert.equal(r.activeNodeId,'two');assert.equal(r.connected,true);
 r=await h.send({action:'activate',nodeId:'one'});assert.equal(r.activeNodeId,'one');assert.equal(r.connected,true);assert.equal(h.storage.desiredNodeId,'one');
 assert.deepEqual(h.commands,['status','select','connect','status','disconnect','select','connect']);assert.equal(h.changes.filter(v=>v[0]==='clear').length,0);
 const count=h.commands.length;await h.send({action:'activate',nodeId:'one'});assert.equal(h.commands.length,count+1,'already active profile only reads status');
});
test('failed switch shows no connected profile and remembers requested profile for retry',async()=>{
 const h=harness({failedNode:'two'});await h.send({action:'activate',nodeId:'one'});const r=await h.send({action:'activate',nodeId:'two'});
 assert.equal(r.ok,false);assert.equal(r.connected,false);assert.equal(r.desired,true);assert.equal(h.storage.desiredNodeId,'two');assert.equal(h.storage.view.busy,false);assert.equal(h.changes.filter(v=>v[0]==='clear').length,0);
 await h.send('disconnect');assert.equal(h.storage.desired,false);
});
test('deleting active profile disables desired connection and prevents automatic switch to another',async()=>{
 const h=harness();await h.send({action:'activate',nodeId:'two'});const r=await h.send({action:'delete',nodeId:'two'});
 assert.equal(r.connected,false);assert.equal(r.desired,false);assert.equal(r.nodes.length,1);assert.equal(h.storage.desiredNodeId,'');assert.deepEqual(h.commands.slice(-2),['disconnect','delete']);
});
test('queued toggles retain exclusive selection and publish busy state for a reopened popup',async()=>{
 const h=harness({delay:10});const first=h.send({action:'activate',nodeId:'two'});await new Promise(r=>setTimeout(r,3));assert.equal(h.storage.view.busy,true);
 const second=h.send({action:'activate',nodeId:'one'});await first;const r=await second;assert.equal(r.activeNodeId,'one');assert.equal(r.connected,true);assert.equal(h.storage.view.busy,false);
 assert.deepEqual(h.commands,['status','select','connect','status','disconnect','select','connect']);
});

test('intentional disconnect ignores delayed stopped and proxy error events',async()=>{
 const h=harness();await h.send('connect');await h.send('disconnect');
 h.listeners.port.receive({event:'stopped',connected:false});h.listeners.proxyError();
 await new Promise(r=>setTimeout(r,10));assert.equal(h.storage.view.error,'');assert.equal(h.storage.view.desired,false);
 h.listeners.port.drop();await new Promise(r=>setTimeout(r,10));assert.equal(h.storage.view.error,'');
});

const settle=()=>new Promise(r=>setTimeout(r,30));
test('browser restart clears legacy intent and proxy without reconnecting or losing preferences',async()=>{
 const h=harness({cold:true,savedDesired:true});h.listeners.startup();await settle();await h.send('status');h.listeners.alarm();await settle();
 assert.equal(h.storage.desired,false);assert.equal(h.local.desired,undefined);assert.equal(h.local.preferences.theme,'dark');assert.ok(h.changes.some(c=>c[0]==='clear'));assert.ok(!h.commands.includes('connect'));
});
test('worker restart in the same browser session retains explicit connection intent',async()=>{
 const h=harness({savedDesired:true});await h.send('status');assert.equal(h.storage.desired,true);assert.ok(h.commands.includes('connect'));assert.equal(h.changes.filter(c=>c[0]==='clear').length,0);
});
test('only closing the last window disconnects; reopening does not reconnect',async()=>{
 const h=harness();await h.send('connect');h.windows.push({id:2,type:'normal'});h.windows.pop();await h.listeners.removed();await settle();assert.equal(h.storage.desired,true);
 h.windows.length=0;await h.listeners.removed();await settle();assert.equal(h.storage.desired,false);assert.equal(h.listeners.port.closed,true);assert.equal(h.storage.view.connected,false);assert.ok(h.changes.some(c=>c[0]==='clear'));
 const count=h.commands.filter(c=>c==='connect').length;h.windows.push({id:3,type:'normal'});h.listeners.created(h.windows[0]);await h.send('status');h.listeners.alarm();await settle();assert.equal(h.commands.filter(c=>c==='connect').length,count);assert.equal(h.storage.desired,false);
});
test('closing during an in-flight activation cannot restore proxy or desired connection',async()=>{
 const h=harness({delay:30});const result=h.send('connect');await new Promise(r=>setTimeout(r,40));h.windows.length=0;await h.listeners.removed();await result;await settle();
 assert.equal(h.storage.desired,false);assert.equal(h.storage.view.connected,false);assert.equal(h.changes.at(-2)[0],'clear');assert.equal(h.changes.at(-1)[0],'rtcClear');assert.equal(h.listeners.port.closed,true);
});

test('toolbar toggles default profile on then off',async()=>{
 const h=harness();await h.send({action:'default',nodeId:'two'});let r=await h.send('toggle');assert.equal(r.connected,true);assert.equal(r.activeNodeId,'two');r=await h.send('toggle');assert.equal(r.desired,false);assert.equal(r.connected,false);
});
test('routing persists domains and applies exact and subdomain bypass while connected',async()=>{
 const h=harness();await h.send('connect');let r=await h.send({action:'routing',domains:'example.com\n*.example.org\nexample.com'});assert.equal(r.ok,true);
 const rules=h.changes.filter(c=>c[0]==='proxy').at(-1)[1].value.rules;assert.ok(rules.bypassList.includes('example.com'));assert.ok(rules.bypassList.includes('*.example.org'));assert.equal(h.local.bypassDomains.length,2);
 r=await h.send({action:'routing',domains:'example.com/path'});assert.equal(r.ok,false);assert.equal(h.local.bypassDomains.length,2);
 const addresses=await h.send({action:'routing',domains:'192.0.2.1\n2001:db8::1'});
 assert.equal(addresses.ok,true);
 const bypass=h.changes.filter(c=>c[0]==='proxy').at(-1)[1].value.rules.bypassList;
 assert.ok(bypass.includes('192.0.2.1'));
 assert.ok(bypass.includes('[2001:db8::1]'));
 assert.ok(!bypass.includes('*.192.0.2.1'));
 await h.send({action:'routing',domains:''});assert.equal(h.changes.filter(c=>c[0]==='proxy').at(-1)[1].value.rules.bypassList.length,3);
});
test('routing synchronizes while desktop owns the VPN without taking the Chrome proxy',async()=>{
 const h=harness({desktopRunning:true,routingDomains:['app.example','browser.example','2001:db8::1']});
 const result=await h.send({action:'routing',domains:'browser.example\n2001:db8::1'});
 assert.equal(result.ok,true);
 const sent=h.requests.find(request=>request.action==='sync-routing');
 assert.deepEqual(Array.from(sent.routingSync.domains),['browser.example','2001:db8::1']);
 assert.deepEqual(Array.from(h.local.bypassDomains),['app.example','browser.example','2001:db8::1']);
 assert.equal(h.storage.desired,false);
 assert.equal(h.changes.length,0);
});
test('deleting default removes stale preference',async()=>{const h=harness();await h.send({action:'default',nodeId:'two'});await h.send({action:'delete',nodeId:'two'});assert.equal(h.local.defaultNodeId,undefined);});

test('desktop remains in control until the Chrome handoff is explicitly confirmed',async()=>{
 const h=harness({desktopRunning:true});
 let response=await h.send('toggle');
 assert.equal(response.confirmDesktop,true);
 assert.equal(response.desktopRunning,true);
 assert.equal(h.storage.desired,false);
 assert.deepEqual(h.commands,['status']);
 assert.deepEqual(h.changes,[]);
 response=await h.send('cancel-handoff');
 assert.equal(response.confirmDesktop,false);
 assert.equal(response.desktopRunning,true);
 await h.send({action:'activate',nodeId:'two'});
 response=await h.send('confirm-handoff');
 assert.equal(response.connected,true);
 assert.equal(response.desktopRunning,false);
 assert.equal(response.activeNodeId,'two');
 assert.equal(h.requests.at(-1).confirmed,true);
});

test('failed Chrome handoff retains the fail-closed browser proxy',async()=>{
 const h=harness({desktopRunning:true,failedConnect:true});
 await h.send('toggle');
 const response=await h.send('confirm-handoff');
 assert.equal(response.ok,false);
 assert.equal(response.desktopRunning,true);
 assert.equal(h.storage.desired,true);
 assert.ok(!h.changes.some(([change])=>change==='clear'));
});

test('desktop handoff clears browser settings before acknowledging it',async()=>{
 const h=harness();
 await h.send('connect');
 h.listeners.port.receive({event:'release-browser',handoffId:42,activeNodeId:'one'});
 await settle();
 assert.deepEqual(h.changes.slice(-2).map(([name])=>name),['rtcClear','clear']);
 assert.equal(h.storage.view.desired,false);
 assert.equal(h.storage.view.connected,false);
 assert.equal(h.storage.view.desktopRunning,true);
 assert.equal(h.requests.at(-1).handoffId,42);
 assert.equal(h.requests.at(-1).handoffError,'');
});

test('failed browser proxy release leaves Chrome fail-closed and reports the error',async()=>{
 const h=harness({failProxyClear:true});
 await h.send('connect');
 h.listeners.port.receive({event:'release-browser',handoffId:43,activeNodeId:'one'});
 await settle();
 assert.equal(h.storage.desired,true);
 assert.equal(h.storage.view.error,'clear failed');
 assert.equal(h.requests.at(-1).handoffId,43);
 assert.equal(h.requests.at(-1).handoffError,'clear failed');
});

test('native messages carry the running extension version, not a file version',async()=>{
 const h=harness();
 await h.send('status');
 assert.equal(h.requests[0].extensionVersion,'1.5.3');
});

test('explicit application restart stops active Chrome VPN before acknowledging',async()=>{
 const h=harness();
 await h.send('connect');
 h.listeners.port.receive({event:'prepare-update',updateId:20,updateVersion:'1.5.4'});
 await settle();
 const ack=h.requests.find(m=>m.action==='update-ack');
 assert.equal(ack.updateError,'');
 assert.equal(h.storage.desired,false);
 assert.equal(h.changes.filter(c=>c[0]==='clear').length,1);
 assert.equal(h.reloads,0);
 assert.equal(h.local.connectPendingAppUpdate.released,false);
});

test('idle update closes native port and reloads only when the expected host is installed',async()=>{
 const h=harness();
 await h.send('status');
 const prior=h.listeners.port;
 prior.receive({event:'prepare-update',updateId:21,updateVersion:'1.5.4'});
 await settle();
 const ack=h.requests.find(m=>m.action==='update-ack');
 assert.equal(ack.updateError,'');
 assert.equal(prior.closed,undefined);
 assert.equal(h.local.connectPendingAppUpdate.released,false);
 prior.receive({event:'release-update',updateId:21,updateVersion:'1.5.4'});
 await settle();
 assert.equal(prior.closed,true);
 assert.equal(h.local.connectPendingAppUpdate.released,true);
 await new Promise(r=>setTimeout(r,1100));
 assert.equal(h.reloads,0,'old host does not count as installed update');
 h.setHostVersion('1.5.4');
 h.listeners.alarm();
 await settle();
 assert.equal(h.reloads,1);
 assert.equal(h.local.preferences.theme,'dark');
 assert.equal(h.local.connectPendingAppUpdate.attempted,true);
});

test('new worker confirms matching host and worker versions after reload',async()=>{
 const h=harness({loadedVersion:'1.5.4',initialHostVersion:'1.5.4',pendingUpdate:{version:'1.5.4',id:21,released:true,attempted:true,deadline:Date.now()+10000}});
 await settle();
 assert.equal(h.requests.find(m=>m.action==='version').extensionVersion,'1.5.4');
 assert.equal(h.local.connectPendingAppUpdate,undefined);
 assert.equal(h.reloads,0);
 assert.equal(h.local.preferences.theme,'dark');
});

test('new worker retries an unresponsive native version handshake within the update deadline',async()=>{
 const h=harness({loadedVersion:'1.5.4',initialHostVersion:'1.5.4',versionFailures:1,pendingUpdate:{version:'1.5.4',id:21,released:true,attempted:true,deadline:Date.now()+15000}});
 await settle();
 const prior=h.listeners.port;
 const until=Date.now()+8000;
 while(h.local.connectPendingAppUpdate&&Date.now()<until)await new Promise(r=>setTimeout(r,50));
 assert.equal(prior.closed,true);
 assert.equal(h.local.connectPendingAppUpdate,undefined);
 assert.equal(h.commands.filter(action=>action==='version').length,2);
});

test('late stopped event does not overwrite desktop handoff state and switching remains repeatable',async()=>{
 const h=harness();
 await h.send('connect');
 for(let i=0;i<3;i++){
  const id=100+i;
  h.listeners.port.receive({event:'release-browser',handoffId:id,activeNodeId:'one'});
  await settle();
  h.listeners.port.receive({event:'stopped',connected:false,desktopRunning:false});
  await settle();
  assert.equal(h.storage.view.desktopRunning,true);
  assert.equal(h.storage.desired,false);
  assert.equal(h.storage.view.connected,false);
  const result=await h.send('connect');
  assert.equal(result.ok,true);
  assert.equal(result.connected,true);
 }
});
