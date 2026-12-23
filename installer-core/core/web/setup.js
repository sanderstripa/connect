const $=id=>document.getElementById(id);
let lang=navigator.language.startsWith('ru')?'ru':'en', light=true, stage='welcome', busy=false, installed=false, chromeReady=false;
const uninstall=window.uninstallMode===true, config=window.setupConfig;
const guidedProduct=config.guided===true, guidedUninstall=uninstall&&config.guidedUninstall===true, guided=guidedProduct&&!uninstall;
document.documentElement.dataset.product=config.id;
const systemTheme=window.matchMedia('(prefers-color-scheme: dark)');
if(guidedProduct){lang='ru';light=config.systemTheme?config.systemTheme==='light':!systemTheme.matches;}
if(guided||guidedUninstall){document.documentElement.dataset.guided='true'}
if(guided){stage='languageStep'}
let retryInstall=false;
const text={ru:{eyebrow:'УСТАНОВКА',remove:'Удалить',removal:'УДАЛЕНИЕ',install:'Установить',settings:'Настройки установки',back:'Назад',language:'Язык',theme:'Тема',light:'Светлая',dark:'Тёмная',path:'Папка установки',browse:'Выбрать…',desktop:'Ярлык на рабочем столе',menu:'Ярлык в меню «Пуск»',chrome:'Расширение Chrome',extensionHint:'Расширение нужно загрузить вручную в Chrome. Установщик подготовит папку и скопирует путь.',accept:'Принять и установить',installing:'Установка…',removing:'Удаление…',success:'Установка завершена',removed:'CONNECT удалён',done:'Готово',launch:'Запустить CONNECT после установки',version:'Версия',close:'Закрыть',minimize:'Свернуть',retry:'Повторить',error:'Не удалось завершить действие. Выйдите из CONNECT через меню трея, отключите расширение Chrome и повторите. Ваши настройки сохраняются.',removeDescription:'Ваши соединения и настройки сохранятся. Перед удалением выйдите из CONNECT через меню трея.',chromeAction:'Открыть Chrome и скопировать путь',chromeGuide:'Путь скопирован. В Chrome включите «Режим разработчика» → «Загрузить распакованное» → вставьте путь (Ctrl+V) и выберите папку. При обновлении нажмите «Обновить» на странице расширений.',chromeError:'CONNECT установлен. Не удалось подготовить Chrome. Нажмите «Открыть Chrome и скопировать путь», чтобы повторить.',launchError:'CONNECT установлен, но запуск не удался. Повторите или выключите тумблер запуска и нажмите «Готово».',folderError:'Не удалось выбрать папку. Укажите полный путь в поле установки.'},en:{eyebrow:'INSTALLATION',removal:'UNINSTALLATION',remove:'Uninstall',install:'Install',settings:'Installation settings',back:'Back',language:'Language',theme:'Theme',light:'Light',dark:'Dark',path:'Installation folder',browse:'Browse…',desktop:'Desktop shortcut',menu:'Start menu shortcut',chrome:'Chrome extension',extensionHint:'Load the extension manually in Chrome. Setup prepares its folder and copies the path.',accept:'Accept and install',installing:'Installing…',removing:'Uninstalling…',success:'Installation complete',removed:'CONNECT uninstalled',done:'Done',launch:'Launch CONNECT after installation',version:'Version',close:'Close',minimize:'Minimize',retry:'Retry',error:'Could not complete the operation. Quit CONNECT from its tray menu, disconnect the Chrome extension and retry. Your settings are preserved.',removeDescription:'Your connections and settings will be kept. Quit CONNECT from its tray menu before uninstalling.',chromeAction:'Open Chrome and copy folder path',chromeGuide:'Path copied. In Chrome enable Developer mode → Load unpacked → paste the path (Ctrl+V) and select the folder. When updating, click Update on the extensions page.',chromeError:'CONNECT is installed. Chrome preparation failed. Click “Open Chrome and copy folder path” to retry.',launchError:'CONNECT is installed but could not be launched. Retry, or turn off launch and click Done.',folderError:'Could not open the folder picker. Enter an absolute installation path in the field.'}};
if(guided){
 Object.assign(text.ru,{next:'Далее',chooseLanguage:'Язык установки',accept:'Установить',settings:'Параметры установки'});
 Object.assign(text.en,{next:'Next',chooseLanguage:'Installation language',accept:'Install',settings:'Installation options'});
}
$('path').value=config.path;
// Normalize only bitmap placement, accounting for transparent margins. Text is never transformed.
for(const img of document.querySelectorAll('.ribbon,.progress-ribbon')){
 const normalize=()=>{const b=config.ribbonBounds;if(!b||b.length!==4)return;const scale=1341/(b[2]-b[0]);const fit=Math.min(img.clientWidth/img.naturalWidth,img.clientHeight/img.naturalHeight);const x=(787.5-img.naturalWidth/2-((b[0]+b[2])/2-img.naturalWidth/2)*scale)*fit;const y=(517-img.naturalHeight/2-((b[1]+b[3])/2-img.naturalHeight/2)*scale)*fit;img.style.transform=`translate(${x}px,${y}px) scale(${scale})`};
 img.addEventListener('load',normalize);new ResizeObserver(normalize).observe(img);if(img.complete)normalize();
}
if(!config.chrome){text.ru.error='Не удалось завершить действие. Ваши настройки сохраняются.';text.en.error='Could not complete the operation. Your settings are preserved.';text.ru.removeDescription='Ваши настройки и пользовательские данные сохранятся. Закройте приложение перед удалением.';text.en.removeDescription='Your settings and user data will be kept. Close the application before uninstalling.'}
if(config.wipeOnUninstall){text.ru.removeDescription='Все данные Aruni, включая профили, историю, закладки, пароли и ключи VPN, будут удалены безвозвратно.';text.en.removeDescription='All Aruni data, including profiles, history, bookmarks, passwords and VPN keys, will be permanently deleted.';text.ru.error='Не удалось завершить удаление Aruni.';text.en.error='Aruni removal could not finish.';}
document.title=config.name;document.querySelectorAll('[data-product-name]').forEach(e=>e.textContent=config.name);
for(const t of Object.values(text))for(const k of ['removed','launch','error','removeDescription','launchError'])t[k]=t[k].replaceAll('CONNECT',config.name);

function render(){const t=text[lang];document.documentElement.lang=lang;document.documentElement.dataset.theme=light?'light':'dark';document.body.dataset.stage=stage;
 for(const name of ['welcome','languageStep','settings','installing','finish','hotkey','confirm'])$(name).hidden=stage!==name;
 const versionText=`${t.version} ${config.version}${config.versionSuffix?' '+config.versionSuffix:''}`;
 const progressValue=Number($('progress').value||0);
 const stageLabels={prepare:{ru:'Подготовка',en:'Preparing'},verify:{ru:'Проверка пакета',en:'Verifying package'},copy:{ru:'Копирование файлов',en:'Copying files'},sandbox:{ru:'Права песочницы',en:'Sandbox permissions'},migrate:{ru:'Перенос профиля',en:'Migrating profile'},register:{ru:'Регистрация',en:'Registering'},remove:{ru:'Удаление файлов',en:'Removing files'},shortcuts:{ru:'Ярлыки',en:'Shortcuts'},done:{ru:'Готово',en:'Done'}};
 const stageDetail=config.progressDetail&&window.progressStage&&stageLabels[window.progressStage]?(' · '+stageLabels[window.progressStage][lang]):'';
 const statusText=(uninstall?t.removing:t.installing)+(config.progressDetail?` ${progressValue}%${stageDetail}`:'');
 const labels={eyebrow:uninstall?t.removal:t.eyebrow,primary:uninstall?t.remove:t.install,settingsButton:t.settings,settingsTitle:t.settings,back:t.back,languageLabel:t.language,themeLabel:t.theme,light:t.light,dark:t.dark,pathLabel:t.path,browse:t.browse,desktopLabel:t.desktop,menuLabel:t.menu,chromeLabel:t.chrome,extensionHint:t.extensionHint,accept:uninstall?t.remove:t.accept,status:statusText,success:uninstall?t.removed:t.success,done:t.done,launchLabel:t.launch,version:versionText,retry:t.retry,chromeSetup:t.chromeAction,removeDescription:t.removeDescription};
 for(const [id,value]of Object.entries(labels))$(id).textContent=value;
 $('languageEyebrow').textContent=t.eyebrow;$('languageSelectLabel').textContent=t.chooseLanguage||t.language;$('next').textContent=t.next||t.install;renderLanguageDropdown();
 $('version').hidden=guidedProduct&&!config.showVersion;$('successCheck').hidden=!(guided||guidedUninstall)||stage!=='finish';document.querySelector('.setting-line').hidden=guided;
 $('settingsButton').hidden=guidedUninstall;
 // Keep language selection in the uninstaller, but never offer a manual theme override for VPN.
 $('themeLabel').hidden=guidedProduct;$('light').parentElement.hidden=guidedProduct;
 if(guided){$('launchLabel').textContent=lang==='ru'?'Запустить приложение':'Launch application';}

 for(const id of ['pathLabel','pathRow','desktopRow','menuRow','chromeRow','extensionHint'])$(id).hidden=uninstall||(['chromeRow','extensionHint'].includes(id)&&!config.chrome);
 $('removeDescription').hidden=!uninstall;$('launchRow').hidden=uninstall;$('chromeGuide').hidden=uninstall||!installed||(!config.chrome||!$('chrome').checked);
 $('chromeNote').textContent=chromeReady?t.chromeGuide:t.chromeError;
 for(const id of ['ru','en'])$(id).setAttribute('aria-pressed',String(id===lang));for(const id of ['light','dark'])$(id).setAttribute('aria-pressed',String((id==='light')===light));
 $('close').setAttribute('aria-label',t.close);$('minimize').setAttribute('aria-label',t.minimize);$('close').disabled=busy;
 document.querySelectorAll('main button,main input,main select').forEach(e=>e.disabled=busy);
 window.setupStages?.[config.postInstall]?.render();
}
async function call(action,data={}){const response=await fetch('/api/'+action,{method:'POST',headers:{'Content-Type':'application/json','X-Setup-Token':window.setupToken},body:JSON.stringify(data)});if(!response.ok){let detail;try{detail=await response.json()}catch{}throw new Error(detail?.error||text[lang].error)}return response.json();}
function error(message){$('error').textContent=message;$('failure').hidden=false}
function clearError(){$('failure').hidden=true}
async function prepareChrome(){try{await call('chrome');chromeReady=true;clearError()}catch{chromeReady=false;error(text[lang].chromeError)}render()}
async function install(){if(busy)return;busy=true;clearError();retryInstall=false;stage='installing';$('progress').value=0;render();
 const timer=setInterval(async()=>{try{const r=await fetch('/api/progress',{headers:{'X-Setup-Token':window.setupToken}});if(r.ok){const p=await r.json();if(busy&&stage==='installing'){if(p.indeterminate)$('progress').removeAttribute('value');else $('progress').value=Math.min(99,p.progress);window.progressStage=p.stage||'';if(config.progressDetail)render()}}}catch{}},150);
 try{await call(uninstall?'uninstall':'install',{desktop:$('desktop').checked,startMenu:$('startMenu').checked,chrome:config.chrome&&$('chrome').checked,path:$('path').value,language:lang,theme:light?'light':'dark'});installed=true;$('progress').value=100;stage='finish';if(!uninstall&&config.postInstall)await window.setupStages[config.postInstall].start();if(!uninstall&&config.chrome&&$('chrome').checked)await prepareChrome()}
 catch(e){stage=guided?'settings':'welcome';retryInstall=guided||guidedUninstall;error(text[lang].error+' '+e.message)}finally{clearInterval(timer);busy=false;render()}}
for(const id of ['ru','en'])$(id).onclick=()=>{lang=id;render()};for(const id of ['light','dark'])$(id).onclick=()=>{light=id==='light';render()};
$('settingsButton').onclick=()=>{clearError();stage='settings';render()};$('back').onclick=()=>{clearError();stage=guided?'languageStep':'welcome';render()};
// Product-styled, keyboard-accessible single-select list; no native select popup.
const languageOptions=[...document.querySelectorAll('#languageChoices [role=option]')];
let languageMenuOpen=false,languageActive=0;
function renderLanguageDropdown(){
 if(!guided||stage!=='languageStep'||busy)languageMenuOpen=false;
 const selected=languageOptions.findIndex(e=>e.dataset.value===lang);
 $('languageSelectValue').textContent=selected>=0?languageOptions[selected].textContent.trim():'Русский';
 $('languageSelect').setAttribute('aria-expanded',String(languageMenuOpen));
 $('languageChoices').hidden=!languageMenuOpen;
 for(const [index,option]of languageOptions.entries()){
  option.setAttribute('aria-selected',String(index===selected));
  option.dataset.active=String(languageMenuOpen&&index===languageActive);
 }
 if(languageMenuOpen)$('languageSelect').setAttribute('aria-activedescendant',languageOptions[languageActive].id);
 else $('languageSelect').removeAttribute('aria-activedescendant');
}
function openLanguageMenu(){if(!guided||stage!=='languageStep'||busy)return;languageActive=Math.max(0,languageOptions.findIndex(e=>e.dataset.value===lang));languageMenuOpen=true;renderLanguageDropdown()}
function closeLanguageMenu(){languageMenuOpen=false;renderLanguageDropdown()}
function chooseLanguage(index){lang=languageOptions[index].dataset.value;languageMenuOpen=false;render();$('languageSelect').focus()}
$('languageSelect').onclick=()=>{if(languageMenuOpen)closeLanguageMenu();else openLanguageMenu()};
for(const [index,option]of languageOptions.entries()){
 option.addEventListener('pointermove',()=>{if(languageMenuOpen&&languageActive!==index){languageActive=index;renderLanguageDropdown()}});
 option.addEventListener('mousedown',e=>e.preventDefault());
 option.onclick=()=>chooseLanguage(index);
}
$('languageSelect').addEventListener('keydown',e=>{
 if(e.key==='Escape'&&languageMenuOpen){e.preventDefault();e.stopPropagation();closeLanguageMenu();return}
 if(e.key==='Tab'){if(languageMenuOpen)closeLanguageMenu();return}
 if(!['ArrowDown','ArrowUp','Home','End','Enter',' '].includes(e.key))return;
 e.preventDefault();e.stopPropagation();
 if(!languageMenuOpen){openLanguageMenu();return}
 if(e.key==='Enter'||e.key===' '){chooseLanguage(languageActive);return}
 if(e.key==='Home')languageActive=0;
 else if(e.key==='End')languageActive=languageOptions.length-1;
 else languageActive=(languageActive+(e.key==='ArrowDown'?1:languageOptions.length-1))%languageOptions.length;
 renderLanguageDropdown();
});
document.addEventListener('pointerdown',e=>{if(languageMenuOpen&&!$('languageDropdown').contains(e.target))closeLanguageMenu()});
$('next').onclick=()=>{closeLanguageMenu();clearError();stage='settings';render()};
if(guidedProduct)systemTheme.addEventListener('change',e=>{light=!e.matches;render()});$('primary').onclick=install;$('accept').onclick=install;
$('browse').onclick=async()=>{try{const r=await call('folder');if(r.path)$('path').value=r.path;clearError()}catch{retryInstall=false;error(text[lang].folderError)}};
$('close').onclick=async()=>{if(!busy)try{await call('close')}catch{error(text[lang].error)}};
$('minimize').onclick=()=>window.wails?.Window?.Minimise();
$('chromeSetup').onclick=prepareChrome;
async function finish(){if(busy)return;busy=true;clearError();try{if(!uninstall&&$('launch').checked)await call('open');await call('close')}catch{error(text[lang].launchError)}finally{busy=false;render()}}
$('done').onclick=finish;$('retry').onclick=()=>{if(stage==='hotkey'||stage==='confirm'){window.setupStages[config.postInstall].save(stage==='confirm')}else if(stage==='finish'){if(!uninstall&&config.chrome&&$('chrome').checked&&!chromeReady)prepareChrome();else finish()}else if(stage==='settings'){if(retryInstall)install();else $('browse').click();}else install()};
window.setupStages?.[config.postInstall]?.init();render();

document.addEventListener('keydown',e=>{if(e.key==='Escape'&&!busy){e.preventDefault();if(stage==='confirm'){stage='hotkey';render()}else if(stage==='settings')$('back').click();else $('close').click()}});
document.addEventListener('keydown',e=>{if(e.key==='Enter'&&e.target===$('path')&&!busy){e.preventDefault();$('accept').click()}});
