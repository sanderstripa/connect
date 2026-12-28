const fs=require('node:fs'),path=require('node:path'),http=require('node:http'),assert=require('node:assert/strict');
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const base=__dirname,out=path.resolve(process.env.INSTALLER_REVIEW_DIR||path.join(__dirname,'../gallery'));fs.mkdirSync(out,{recursive:true});
const products={vpn:{id:'connect',name:'Connect VPN',version:'0.2.6',chrome:true},screenshot:{id:'screenshot',name:'Screenshot',version:'0.7.1',postInstall:'hotkey'},screencast:{id:'screencast',name:'Screencast',version:'0.4.1'},torrent:{id:'torrent',name:'Torrent',version:'0.2.9'},soulu:{id:'soulu',name:'Soulu',version:'1.0.60-beta'},aruni:{id:'aruni',name:'Aruni',version:'1.1.0'}};
for(const [id,p]of Object.entries(products)){Object.assign(p,JSON.parse(fs.readFileSync(path.join(base,'products',(id==='vpn'?'connect':id)+'.json'),'utf8')))}
const server=http.createServer((req,res)=>{
 const [id,...parts]=req.url.split('/').filter(Boolean);if(!products[id]){res.writeHead(404).end();return}
 const config={...products[id],path:'C:\\Programs\\'+products[id].name};let name=parts.join('/');const uninstall=name==='uninstall';if(uninstall)name='';
 if(!name){res.setHeader('Content-Type','text/html;charset=utf-8');let html=fs.readFileSync(base+'/core/web/index.html','utf8').replaceAll('__TOKEN__','review').replaceAll('__MODE__',String(uninstall)).replaceAll('__CONFIG__',JSON.stringify(config));if(config.stylesheet)html=html.replace('</head>',`<link rel="stylesheet" href="${config.stylesheet}"></head>`);return res.end(html)}
 let file=path.join(base,'core/web',name);if(name==='assets/mobius.png'&&id!=='vpn')file=path.join(base,'adapters',id,'ribbon.png');
 if(name==='wails/runtime.js'){res.setHeader('Content-Type','text/javascript');return res.end('')}
 if(!fs.existsSync(file)){res.writeHead(404).end();return};res.setHeader('Content-Type',name.endsWith('.js')?'text/javascript':name.endsWith('.css')?'text/css':name.endsWith('.png')?'image/png':name.endsWith('.ttf')?'font/ttf':'application/octet-stream');res.end(fs.readFileSync(file));
});
(async()=>{await new Promise(r=>server.listen(0,'127.0.0.1',r));const port=server.address().port;let browser;const results=[],acceptPositions=[];
try{
 browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'C:/Program Files/Google/Chrome/Application/chrome.exe',headless:true});
 for(const [id,config]of Object.entries(products)){
  const guided=config.guided===true;
  const context=await browser.newContext({viewport:{width:840,height:540},deviceScaleFactor:1,colorScheme:'dark'});const page=await context.newPage();const errors=[];page.on('pageerror',e=>errors.push(e.message));
  let calls=[],actions=[],cancel=false,fail=false;
  await page.route('**/api/**',async route=>{const action=route.request().url().split('/api/')[1];actions.push(action);let body={ok:true};if(action==='folder')body=cancel?{path:'',cancelled:true}:{path:'C:\\Chosen folder\\'+config.name};if(action==='hotkey-current')body={vk:44,mod:0};if(action==='hotkey-save')body={relogin:true};if(action==='install'){calls.push(JSON.parse(route.request().postData()));if(fail)return route.fulfill({status:500,json:{error:'TEST disk error'}})}if(action==='progress')body={progress:35};return route.fulfill({status:200,json:body})});
  await page.goto(`http://127.0.0.1:${port}/${id}/`);await page.evaluate(()=>document.fonts.ready);assert.equal(await page.locator(guided?'#next':'#primary').textContent()!== '',true);
  const font=id==='aruni'
   ? await page.evaluate(async()=>{await document.fonts.load('14px Inter');return document.fonts.check('14px Inter')&&[...document.fonts].some(f=>f.family==='Inter'&&f.status==='loaded')})
   : await page.evaluate(()=>document.fonts.check('14px Montserrat')&&[...document.fonts].some(f=>f.family==='Montserrat'&&f.status==='loaded'));
  assert(font,'font not loaded');
  if(id==='aruni')assert.equal(await page.locator('h1[data-product-name]').first().textContent(),'Aruni');
  if(guided){
   assert.equal(await page.locator('#languageSelectValue').textContent(),'Русский');
   assert.equal(await page.locator('#version').isVisible(),id==='aruni');
   if(id==='aruni')assert.equal(await page.locator('#version').textContent(),'Версия 1.1.0 Preview');
   assert.equal(await page.locator('#languageStep').isVisible(),true);
   assert.equal(await page.locator('#accept').isVisible(),false);
   assert.equal(await page.evaluate(()=>document.documentElement.dataset.theme),'dark');
   const selector=page.locator('#languageSelect'), menu=page.locator('#languageChoices');
   assert.equal(await selector.getAttribute('aria-expanded'),'false');
   await selector.click();assert(await menu.isVisible());
   assert.equal(await page.locator('#languageOptionRu').getAttribute('aria-selected'),'true');
   // The custom popup, checkmark and inset arrow must follow product design in both themes.
   for(const theme of ['light','dark']){
    await page.emulateMedia({colorScheme:theme});await page.waitForFunction(t=>document.documentElement.dataset.theme===t,theme);
    if(id==='vpn'){assert.equal(await page.locator('#languageStep h1').textContent(),'Connect VPN');assert.equal(await page.locator('#languageEyebrow').isVisible(),false);assert.equal((await page.locator('#languageStep .ribbon').boundingBox()).width,860);assert.equal(await page.locator('footer').evaluate(e=>getComputedStyle(e).borderTopWidth),'1px')}
    const geometry=await page.evaluate(()=>{const a=document.querySelector('#languageSelect').getBoundingClientRect(),b=document.querySelector('.language-chevron').getBoundingClientRect(),c=document.querySelector('#languageChoices').getBoundingClientRect(),r=getComputedStyle(document.querySelector('#languageChoices')),o=getComputedStyle(document.querySelector('#languageOptionRu'));return {inset:a.right-b.right,below:c.top-a.bottom,w:c.width,trigger:a.width,radius:r.borderRadius,bg:r.backgroundColor,font:o.fontFamily,h:o.height}});
    assert(geometry.inset>=14&&geometry.inset<=17);assert.equal(geometry.below,4);assert.equal(geometry.w,geometry.trigger);assert.equal(geometry.radius,'9px');assert.equal(geometry.h,'34px');assert(geometry.font.includes(id==='aruni'?'Inter':'Montserrat'));assert.equal(geometry.bg,theme==='light'?'rgb(252, 252, 253)':'rgb(17, 18, 21)');
    await page.screenshot({path:path.join(out,id+'-ru-'+theme+'-language-open.png')});
   }
   await selector.press('Escape');assert.equal(await selector.getAttribute('aria-expanded'),'false');assert(await page.locator('#languageStep').isVisible());
   await selector.press('ArrowDown');await selector.press('ArrowDown');await selector.press('Enter');
   assert.equal(await page.locator('#languageSelectValue').textContent(),'English');assert.equal(await selector.getAttribute('aria-expanded'),'false');
   await selector.click();assert.equal(await page.locator('#languageOptionEn').getAttribute('aria-selected'),'true');
   await page.locator('#languageOptionRu').click();assert.equal(await page.locator('#languageSelectValue').textContent(),'Русский');
   await selector.click();await page.locator(id==='vpn'?'#languageStep h1':'#languageEyebrow').click();assert.equal(await selector.getAttribute('aria-expanded'),'false');
   await selector.click();await page.locator('#languageOptionEn').click();assert.equal(await page.locator('#languageSelectValue').textContent(),'English');
   await page.locator('#next').click();
   assert.equal(await page.locator('.setting-line').isVisible(),false);
   await page.locator('#back').click();
   assert.equal(await page.locator('#languageSelectValue').textContent(),'English');
   await page.locator('#next').click();
  }else{await page.locator('#settingsButton').click();await page.locator('#en').click();await page.locator('#dark').click();}await page.locator('#path').fill('C:\\Manual path\\'+config.name);cancel=true;await page.locator('#browse').click();await page.waitForTimeout(50);assert.equal(await page.locator('#path').inputValue(),'C:\\Manual path\\'+config.name);cancel=false;await page.locator('#browse').click();await page.waitForTimeout(50);assert.equal(await page.locator('#path').inputValue(),'C:\\Chosen folder\\'+config.name);
  await page.locator('#desktop').uncheck();await page.locator('#startMenu').uncheck();
  if(guided&&config.chrome){assert(await page.locator('#chromeRow').isVisible());assert.equal(await page.locator('#chrome').isChecked(),false);await page.locator('#chrome').check();}
  if(guided&&!config.chrome){assert.equal(await page.locator('#chromeRow').isVisible(),false);}
  fail=true;await page.locator('#accept').click();await page.locator('#failure').waitFor({state:'visible'});assert.equal(calls.length,1);assert.equal(calls[0].language,'en');assert.equal(calls[0].theme,'dark');assert.equal(calls[0].desktop,false);assert.equal(calls[0].startMenu,false);assert.equal(calls[0].chrome,!!config.chrome&&guided);assert.equal(calls[0].path,'C:\\Chosen folder\\'+config.name);assert.equal(await page.locator('#finish').isVisible(),false);
  fail=false;await page.locator('#retry').click();await page.waitForFunction(()=>document.body.dataset.stage==='finish'||document.body.dataset.stage==='hotkey');
  if(config.postInstall){assert.equal(await page.locator('#hotkey').isVisible(),true);await page.locator('#hotkeyNext').click();await page.locator('#confirm').waitFor({state:'visible'});await page.locator('#hotkeyCancel').click();await page.locator('#hotkeyNext').click();await page.locator('#hotkeyReplace').click();await page.locator('#finish').waitFor({state:'visible'});assert(await page.locator('#hotkeyRelogin').isVisible())}
  if(guided){
    assert(await page.locator('#successCheck').isVisible());assert(await page.locator('#launch').isChecked());
    if(config.chrome){assert(await page.locator('#chromeGuide').isVisible());assert(actions.includes('chrome'));
    assert((await page.locator('#chromeNote').textContent()).includes('Path copied'));
    await page.locator('#chromeSetup').click();await page.waitForFunction(()=>!document.getElementById('failure').hidden||document.getElementById('chromeNote').textContent.includes('Path copied'));}
  }
  const pages=[guided?'languageStep':'welcome','settings','installing','finish',...(config.postInstall?['hotkey','confirm']:[])];
  for(const theme of ['light','dark'])for(const locale of ['ru','en'])for(const screen of pages){await page.emulateMedia({colorScheme:theme});await page.evaluate(({theme,locale,screen})=>{light=theme==='light';lang=locale;stage=screen;busy=screen==='installing';installed=true;window.progressStage=screen==='installing'?'copy':'';document.getElementById('progress').value=screen==='installing'?50:35;render()},{theme,locale,screen});if(id==='aruni'&&screen==='installing')assert((await page.locator('#status').textContent()).includes('50%'));assert.equal(await page.evaluate(()=>getComputedStyle(document.body).backgroundColor),theme==='light'?(id==='vpn'?'rgb(250, 252, 250)':'rgb(252, 252, 253)'):'rgb(8, 9, 11)');if(screen!=='installing'){await page.locator('#close').hover();assert.equal(await page.locator('#close').evaluate(e=>getComputedStyle(e,'::before').borderRadius),'50%');await page.mouse.move(0,0)}if(guided&&screen==='settings'){const a=await page.locator('#accept').boundingBox(),b=await page.locator('#back').boundingBox();if(config.chrome){const h=await page.locator('#extensionHint').boundingBox();assert(h.y+h.height<a.y,'Chrome hint overlaps navigation')}assert.equal(a.y,b.y)}if(guided&&screen==='finish'){const done=await page.locator('#done').boundingBox(),footer=await page.locator('footer').boundingBox();assert(done.y+done.height<footer.y,'Completion action overlaps footer')};if(screen==='settings'&&!guided){acceptPositions.push({id,theme,locale,rect:await page.locator('#accept').boundingBox()})}await page.screenshot({path:path.join(out,`${id}-${locale}-${theme}-${screen}.png`)})}
  if(guided){await page.locator('#launch').uncheck();await page.locator('#done').click();await page.waitForFunction(()=>!busy);assert(actions.includes('close'));assert(!actions.includes('open'));await page.locator('#launch').check();await page.locator('#done').click();await page.waitForFunction(()=>!busy);assert(actions.includes('open'));assert.deepEqual(errors,[])}
  const metrics=await page.evaluate(()=>Object.fromEntries(['primary','path','browse','done','version'].map(id=>{const e=document.getElementById(id),s=getComputedStyle(e);return[id,{font:s.fontFamily,fontSize:s.fontSize,cursor:s.cursor}]})));assert.equal(metrics.path.cursor,'text');assert.equal(metrics.browse.cursor,'pointer');
  assert.deepEqual(errors,[]);results.push({id,font,protocol:true,errors,metrics});await context.close();
 }
 const removal=await browser.newContext({viewport:{width:840,height:540},colorScheme:'light'});const removalPage=await removal.newPage();let removed=false;
 await removalPage.route('**/api/**',async route=>{if(route.request().url().endsWith('/uninstall'))removed=true;return route.fulfill({status:200,json:{ok:true,progress:50}})});
 await removalPage.goto(`http://127.0.0.1:${port}/vpn/uninstall`);assert.equal(await removalPage.locator('#version').isVisible(),false);assert.equal(await removalPage.locator('html').getAttribute('data-theme'),'light');await removalPage.locator('#settingsButton').click();assert.equal(await removalPage.locator('#light').isVisible(),false);await removalPage.locator('#en').click();await removalPage.locator('#accept').click();await removalPage.locator('#finish').waitFor({state:'visible'});assert(removed);assert.equal(await removalPage.locator('#launchRow').isVisible(),false);await removal.close();
 const aruniRemoval=await browser.newContext({viewport:{width:840,height:540},colorScheme:'light'});const aruniRemovalPage=await aruniRemoval.newPage();
 await aruniRemovalPage.route('**/api/**',async route=>route.fulfill({status:200,json:{ok:true,progress:50}}));
 await aruniRemovalPage.goto(`http://127.0.0.1:${port}/aruni/uninstall`);await aruniRemovalPage.evaluate(()=>document.fonts.ready);
 assert.equal(await aruniRemovalPage.locator('#primary').textContent()!=='',true);
 assert.equal(await aruniRemovalPage.locator('#settingsButton').isVisible(),false);
 assert.equal(await aruniRemovalPage.locator('h1[data-product-name]').first().textContent(),'Aruni');
 assert.equal(await aruniRemovalPage.locator('#version').textContent(),'Версия 1.1.0 Preview');
 assert((await aruniRemovalPage.locator('#removeDescription').textContent()).includes('безвозвратно'));
 await aruniRemovalPage.screenshot({path:path.join(out,'aruni-uninstall-welcome.png')});
 await aruniRemovalPage.locator('#primary').click();await aruniRemovalPage.locator('#finish').waitFor({state:'visible'});
 assert.equal(await aruniRemovalPage.locator('#launchRow').isVisible(),false);
 await aruniRemovalPage.screenshot({path:path.join(out,'aruni-uninstall-done.png')});
 await aruniRemoval.close();
 // High DPI checks use browser scaling; they do not certify the native Windows window.
 for(const dpi of [1.25,1.5,2]){const c=await browser.newContext({viewport:{width:840,height:540},deviceScaleFactor:dpi});const p=await c.newPage();await p.goto(`http://127.0.0.1:${port}/vpn/`);await p.evaluate(()=>document.fonts.ready);await p.locator('#next').click();assert.equal(await p.locator('#path').isVisible(),true);await p.screenshot({path:path.join(out,`dpi-${dpi}.png`)});await c.close()}
 for(const p of acceptPositions){const ref=acceptPositions.find(r=>r.id==='screenshot'&&r.theme===p.theme&&r.locale===p.locale);assert(Math.abs(p.rect.y-ref.rect.y)<0.02,`Accept button moved: ${p.id} ${p.rect.y} vs VPN ${ref.rect.y}`);assert.equal(p.rect.height,ref.rect.height)}
 fs.writeFileSync(path.join(out,'accept-positions.json'),JSON.stringify(acceptPositions,null,2));
 fs.writeFileSync(path.join(out,'checks.json'),JSON.stringify({renderer:'Chrome; same shared UI source; API calls mocked; no installations performed',results,dpi:[1,1.25,1.5,2]},null,2));
 const images=fs.readdirSync(out).filter(n=>n.endsWith('.png'));fs.writeFileSync(path.join(out,'index.html'),`<!doctype html><meta charset="utf-8"><title>CONNECT Installer — UI review</title><style>body{font-family:system-ui;background:#202122;color:#eee;margin:30px}img{width:840px;max-width:100%;border:1px solid #777}figure{margin:24px 0}figcaption{margin:8px 0}</style><h1>CONNECT Installer — UI review</h1><p>Chrome, 840 × 540, DPI 100%. API responses and installation states are simulated for visual review. These are not proof of installation or native Wails startup.</p>`+images.map(n=>`<figure><figcaption>${n}</figcaption><img loading="lazy" src="${n}"></figure>`).join(''));console.log(JSON.stringify({passed:results.length,screenshots:images.length,results:results.map(r=>r.id)}));
}finally{if(browser)await browser.close();server.close()}})().catch(e=>{console.error(e);server.close();process.exitCode=1});
