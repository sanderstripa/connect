// The application executable, native helper, WebView2 and VPN are real;
// only the upstream VLESS server belongs to the disposable test fixture.
import {chromium} from '../frontend/node_modules/playwright/index.mjs';
import assert from 'node:assert/strict';
const endpoint='http://127.0.0.1:'+process.argv[2];
let browser;
const deadline=Date.now()+60000;
while(Date.now()<deadline){
  try{browser=await chromium.connectOverCDP(endpoint,{timeout:1000});break;}catch{await new Promise(r=>setTimeout(r,200));}
}
if(!browser)throw new Error('WebView2 CDP endpoint unavailable');
let page;
while(Date.now()<deadline){
  for(const ctx of browser.contexts())for(const p of ctx.pages()){
    try{if(await p.locator('.power-button').count()){page=p;break;}}catch{}
  }
  if(page)break;
  await new Promise(r=>setTimeout(r,100));
}
if(!page)throw new Error('CONNECT main WebView did not load');
const button=page.locator('.power-button');
const measure=async connected=>{
  await page.evaluate(()=>{window.__connectCIClick=0;document.querySelector('.power-button').addEventListener('click',()=>{window.__connectCIClick=performance.now()},{once:true,capture:true});});
  await button.click({timeout:15000});
  await page.waitForFunction(connected=>{
    const button=document.querySelector('.power-button');
    return button&&!button.disabled&&!button.classList.contains('working')&&button.classList.contains('connected')===connected&&window.__connectCIClick>0;
  },connected,{timeout:18000});
  const elapsed=await page.evaluate(()=>performance.now()-window.__connectCIClick);
  console.log('Real WebView VPN '+(connected?'connect':'disconnect')+' click: '+elapsed.toFixed(1)+' ms');
  assert.ok(elapsed<=3000,'3 second click-to-state budget exceeded: '+elapsed);
};
try{
  await button.waitFor({state:'visible',timeout:60000});
  await measure(true);
  await measure(false);
}finally{
  // Use the ordinary main-window quit shortcut to run native shutdown.
  try{
    await page.waitForFunction(()=>!document.querySelector('.power-button')?.classList.contains('working'),{},{timeout:20000});
    if(await button.evaluate(b=>b.classList.contains('connected')))await button.click();
    await page.waitForFunction(()=>!document.querySelector('.power-button')?.classList.contains('working'),{},{timeout:20000});
  }catch{}
  try{await page.keyboard.press('Control+q');}catch{}
  // Closing a CDP connection must not terminate the external application.
  await browser.close().catch(()=>{});
}
