import {test,expect} from '@playwright/test';
import fs from 'node:fs';import path from 'node:path';
import {compareVersion} from '../src/updateVersions';
const bindings=fs.readFileSync(path.resolve('bindings/github.com/SUDOKU-ASCII/sudoku-desktop/app.ts'),'utf8');
const ids=Object.fromEntries([...bindings.matchAll(/export function (\w+)\([^]*?\$Call.ByID\((\d+)/g)].map(m=>[Number(m[2]),m[1]]));
test('updates show installed versions, preview releases, per-component updates and rollback',async({page})=>{
 let cfg:any={version:7,activeNodeId:'',nodes:[],routing:{proxyMode:'global',customRules:''},tun:{enabled:true},core:{autoStart:false},ui:{theme:'light',language:'ru'}};
 const versions:any={app:'1.5.3',xray:'v26.11.9',geo:'202612182203',tsudoku:'v2.0.0'};const previous:any={geo:'202612172203'};const calls:any[]=[];let appProgress={phase:'available',downloaded:0,total:0};
 let updatesAvailable=false,bundledXray=false;
 const catalog:any={tsudoku:[{version:'v2.0.0',prerelease:false}],app:[{version:'v1.5.4',prerelease:false},{version:'v1.5.3',prerelease:false},{version:'v1.5.2',prerelease:false}],xray:[{version:'v26.12.1-rc.2',prerelease:true},{version:'v26.12.1',prerelease:false},{version:'v26.11.9',prerelease:false}],geo:[{version:'202612202203',prerelease:false},{version:'202612182203',prerelease:false},{version:'202612172203',prerelease:false}]};
 page.on('dialog',()=>{throw new Error('Updates must start without a confirmation dialog')});
 await page.route('**/wails/runtime',async route=>{const req=route.request().postDataJSON();let result:any=null;if(req.object===0){const method=req.args.methodName?.split('.').pop()||ids[req.args.methodID];const args=req.args.args||[];
 if(method==='GetConfig')result=cfg;if(method==='GetState')result={running:false,traffic:{recentBandwidth:[]},recentLogs:[],kernel:{}};
 if(method==='SaveConfig')cfg=args[0];
 if(method==='GetUpdateStatus'){const [id,check,preview]=args;calls.push({method,id,check,preview});result={id,installed:versions[id],build:id==='xray'&&bundledXray?'Connect':'',previous:previous[id]||'',source:'official/repository',releases:check?catalog[id].filter((r:any)=>(preview||!r.prerelease)&&(updatesAvailable||compareVersion(id,r.version,versions[id])!==1)):[],error:''}}
 if(method==='GetApplicationUpdateProgress')result=appProgress;
 if(method==='PrepareApplicationUpdate'){calls.push({method,version:args[0]});appProgress={phase:'downloading',downloaded:50,total:100};await new Promise(r=>setTimeout(r,700));appProgress={phase:'installing',downloaded:100,total:100};await new Promise(r=>setTimeout(r,700));appProgress={phase:'ready',downloaded:100,total:100};result=null;}
 if(method==='RestartApplicationUpdate'){calls.push({method});appProgress={phase:'restarting',downloaded:100,total:100};result=null;}
 if(method==='UpdateComponent'){const [id,version]=args;calls.push({method,id,version});previous[id]=versions[id];versions[id]=version;result={version}}
 if(method==='RollbackComponent'){const [id]=args;calls.push({method,id});[versions[id],previous[id]]=[previous[id],versions[id]];result={version:versions[id]}}
 }await route.fulfill({contentType:'application/json',body:JSON.stringify(result)})});
 await page.goto('/');
 const headerGeometry=()=>page.locator('.titlebar, .wordmark, .window-minimize, .window-close').evaluateAll(elements=>elements.map(e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,w:r.width,h:r.height}}));
 await expect(page.getByRole('button',{name:'Настройки',exact:true})).toBeVisible();
 const header=await headerGeometry();
 await page.getByRole('button',{name:'Настройки',exact:true}).click();
 await expect(page.locator('.page-settings')).toBeVisible();
 expect(await headerGeometry()).toEqual(header);
 await page.getByRole('button',{name:'Обновление',exact:true}).click();
 await expect(page.getByRole('heading',{name:'ОБНОВЛЕНИЯ',exact:true})).toBeVisible();
 expect(await headerGeometry()).toEqual(header);
 const chooseVersion=async (trigger:any, value:string)=>{await trigger.click();await page.getByRole('listbox').locator('[data-version="'+value+'"]').click()};
 const versionTexts=async(trigger:any)=>{await trigger.click();const texts=await page.getByRole('listbox').getByRole('option').allTextContents();await page.keyboard.press('Escape');return texts};
 const refresh=page.getByRole('button',{name:'Проверить обновления',exact:true});
 await expect(refresh).toBeEnabled();
 await expect(page.getByRole('heading',{name:'У вас последняя версия'})).toBeVisible();
 await expect(page.locator('.updates-heading button')).toHaveCount(1);
 const x=page.getByRole('article',{name:'Xray',exact:true});
 const app=page.getByRole('article',{name:'Connect VPN',exact:true});
 const select=x.getByRole('combobox');
 await expect(select).toContainText('v26.11.9');
 expect((await versionTexts(select)).join(' ')).toContain('v26.11.9 · установлена');
 expect((await versionTexts(select)).join(' ')).not.toContain('rc.2');
 await expect(x.getByText('Актуально',{exact:true})).toBeVisible();
 await expect(page.locator('.update-row')).toHaveCount(4);
 await expect(page.getByText('Актуально',{exact:true})).toHaveCount(4);
 const geo=page.getByRole('article',{name:'GeoIP / GeoSite',exact:true});
 await expect(geo.getByText('Актуально',{exact:true})).toBeVisible();
 expect((await versionTexts(geo.getByRole('combobox'))).join(' ')).not.toContain('202612172203');
 if(process.env.SUDOKU_PREVIEW_DIR){
  const capture=async (theme:'light'|'dark',state:'up-to-date'|'update-available')=>{
    await page.locator('html').evaluate((e,t)=>e.setAttribute('data-theme',t),theme);
    await page.mouse.move(2,2);
    await page.waitForTimeout(300);
    await page.screenshot({path:path.join(process.env.SUDOKU_PREVIEW_DIR,'CONNECT-'+theme+'-'+state+'.png')});
  };
  await expect(page.getByRole('heading',{name:'У вас последняя версия'})).toBeVisible();
  await capture('light','up-to-date');
  await capture('dark','up-to-date');
  updatesAvailable=true;await refresh.click();await expect(refresh).toBeEnabled();
  await expect(page.getByRole('heading',{name:'Доступны обновления'})).toBeVisible();
  await chooseVersion(app.getByRole('combobox'),'v1.5.4');
  await expect(app.getByRole('button',{name:'Обновить',exact:true})).toBeEnabled();
  await capture('dark','update-available');
  await capture('light','update-available');
  await chooseVersion(app.getByRole('combobox'),'1.5.3');
 }

 updatesAvailable=true;await refresh.click();await expect(refresh).toBeEnabled();
 await expect(page.getByRole('heading',{name:'Доступны обновления'})).toBeVisible();
 await expect(select).toContainText('v26.12.1');
 await expect(app.getByRole('combobox')).toContainText('v1.5.4');
 await expect(geo.getByRole('combobox')).toContainText('202612202203');
 await expect(x.getByRole('button',{name:'Обновить',exact:true})).toBeEnabled();
 // The automatic catalog refresh may change the summary and scroll offset.
 // Compare the button's position inside its row across explicit selections.
 const buttonGeometry=()=>x.getByRole('button').evaluate(e=>{
  const b=e.getBoundingClientRect(),row=e.closest('.update-row')!.getBoundingClientRect();
  return {x:b.x-row.x,y:b.y-row.y,width:b.width,height:b.height};
 });
 const before=await buttonGeometry();
 await chooseVersion(select,'v26.11.9');
 await expect(x.getByText('Актуально',{exact:true})).toBeVisible();
 await chooseVersion(select,'v26.12.1');
 await expect(x.getByRole('button',{name:'Обновить',exact:true})).toBeEnabled();
 expect(await buttonGeometry()).toEqual(before);
 expect(calls.filter(c=>c.method==='UpdateComponent')).toHaveLength(0);
 await x.getByRole('button',{name:'Обновить',exact:true}).click();
 await expect(select).toContainText('v26.12.1');
 await expect(x.getByText('Актуально',{exact:true})).toBeVisible();
 await chooseVersion(select,'v26.11.9');
 await x.getByRole('button',{name:'Откат',exact:true}).click();
 await expect(select).toContainText('v26.12.1');
 expect((await versionTexts(select)).join(' ')).toContain('v26.11.9 · установлена');
 const preview=page.getByRole('switch',{name:'Предварительные выпуски'});
 const checksBefore=calls.filter(c=>c.method==='GetUpdateStatus').length;
 await page.locator('.preview-row').click({position:{x:12,y:12}});
 await page.locator('.preview-row').click({position:{x:220,y:12}});
 await expect(preview).not.toBeChecked();
 expect(calls.filter(c=>c.method==='GetUpdateStatus')).toHaveLength(checksBefore);
 await preview.click();
 await expect(preview).toBeChecked();
 await expect(refresh).toBeEnabled();expect((await versionTexts(select)).join(' ')).toContain('v26.12.1-rc.2 · предварительная');
 await expect(refresh).toBeEnabled();
 expect((await versionTexts(select)).map(t=>t.trim())).toEqual(['v26.12.1','v26.12.1-rc.2 · предварительная','v26.11.9 · установлена']);
 await page.getByRole('switch',{name:'Предварительные выпуски'}).uncheck();
 expect((await versionTexts(select)).join(' ')).not.toContain('rc.2');
 await expect(refresh).toBeEnabled();
 await refresh.click();
 await expect(refresh).toBeEnabled();
 // The redesigned, two-line component list can scroll vertically in compact mode.
 // Ensure it never clips horizontally, and every control remains reachable.
 const pageFits=()=>page.locator('.page-updates').evaluate(el=>el.scrollWidth<=el.clientWidth);
 for(const width of [410,360]){
   await page.setViewportSize({width,height:660});expect(await pageFits()).toBe(true);
   const preview=page.locator('.preview-row');await preview.scrollIntoViewIfNeeded();await expect(preview).toBeInViewport();
   for(const row of await page.locator('.update-row').all()){await row.scrollIntoViewIfNeeded();await expect(row).toBeInViewport();}
 }
 await page.setViewportSize({width:410,height:660});
 // Verified Connect-patched Xray releases are independently installable.
 // Updating and rolling back do not require a Connect application release.
 bundledXray=true;versions.xray='v26.11.9';previous.xray='';
 catalog.xray=[{version:'v26.12.31',prerelease:false},{version:'v26.12.22',prerelease:false},{version:'v26.11.9',prerelease:false}];
 const previousUpdates=calls.filter(c=>c.method==='UpdateComponent').length;
 await refresh.click();await expect(refresh).toBeEnabled();
 await expect(select).toContainText('v26.12.31');
 await expect(x.getByText('Установлена: v26.11.9',{exact:true})).toBeVisible();
 await expect(x.getByRole('button',{name:'Обновить',exact:true})).toBeEnabled();
 expect((await versionTexts(select)).join(' ')).toContain('v26.12.22');
 await x.getByRole('button',{name:'Обновить',exact:true}).click();
 await expect(x.getByText('Актуально',{exact:true})).toBeVisible();
 await expect(select).toContainText('v26.12.31');
 expect(calls.filter(c=>c.method==='UpdateComponent')).toHaveLength(previousUpdates+1);
 await chooseVersion(select,'v26.11.9');
 await x.getByRole('button',{name:'Откат',exact:true}).click();
 await expect(select).toContainText('v26.12.31');
 expect((await versionTexts(select)).join(' ')).toContain('v26.11.9 · установлена');
 await chooseVersion(app.getByRole('combobox'),'v1.5.4');
 await app.getByRole('button',{name:'Обновить',exact:true}).click();
 await expect(app.getByRole('button',{name:'Загрузка…'})).toBeDisabled();
 await expect(app.getByRole('button',{name:'Установка…'})).toBeDisabled();
 // The update automatically starts the prepared restart without a second click.
 await expect(app.getByRole('button',{name:'Перезапуск…'})).toBeDisabled();
 expect(calls.filter(c=>c.method==='PrepareApplicationUpdate')).toEqual([{method:'PrepareApplicationUpdate',version:'v1.5.4'}]);
 expect(calls.filter(c=>c.method==='RestartApplicationUpdate')).toHaveLength(1);
 expect(calls.some(c=>c.method==='UpdateComponent'&&c.id==='app')).toBe(false);
});
test('version ordering respects component packages and prereleases',()=>{
 expect(compareVersion('xray','v26.12.1-rc.10','v26.12.1-rc.2')).toBe(1);
 expect(compareVersion('app','1.5.4-rc.1','1.5.4')).toBe(-1);
 expect(compareVersion('geo','202612182203','202612172203')).toBe(1);
 expect(compareVersion('xray','v26.12.1','SHA256 abcd')).toBeUndefined();
});
