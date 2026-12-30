<script setup lang="ts">
import {
  computed,
  onMounted,
  onBeforeUnmount,
  ref,
  watch,
  nextTick,
} from "vue";
import { Window, Events, Browser, Call } from "@wailsio/runtime";
import {
  Power,
  Plus,
  X,
  Minus,
  ArrowLeft,
  Check,
  ChevronRight,
  ChevronDown,
  Trash2,
  RefreshCw,
  Palette,
  ArrowDown,
  ArrowUp,
  ShieldCheck,
  Copy,
  Chrome, Maximize2, Minimize2, LayoutDashboard, Network, Route, ChartNoAxesColumn, Settings2, Globe, Plug, Puzzle, FileText,
} from "lucide-vue-next";
import { backendApi as api } from "./api";
import type { AppConfig, RuntimeState, UsageDay } from "./types";
import ModeSelect from "./ModeSelect.vue";
import UpdatesPanel from "./UpdatesPanel.vue";
import MonitorPanel from "./components/MonitorPanel.vue";
import { useTransientError } from "./composables/useTransientError";
const appVersion = ref("…");
const hoveredWindowControl = ref("");
function resetWindowControls() { hoveredWindowControl.value = ""; }
const closingToTray = ref(false);
async function hideToTray() {
  if (closingToTray.value) return;
  closingToTray.value = true;
  try {
    resetWindowControls();
    await flushSettings();
    importing.value = false;
    browserHandoff.value = false;
    closeAllConfirm.value = false;
    page.value = "home";
    section.value = "menu";
    await nextTick();
    await Window.Hide();
  } finally {
    closingToTray.value = false;
  }
}
const openConnect = () => Browser.OpenURL("https://connect.sanderstripa.com/");
const draft = ref<AppConfig>();
const config = ref<AppConfig>(),
  state = ref<RuntimeState>();
type Page = "home" | "settings" | "servers" | "logs" | "updates" | "connections" | "statistics";
type Section = "menu" | "appearance" | "connection" | "routing" | "protocols" | "browser" | "diagnostics";
const page = ref<Page>("home");
const section = ref<Section>("menu");
const expanded = ref(false), resizing = ref(false);
const usage = ref<UsageDay[]>([]);
const usageAvailable = ref(false);
const lifetimeBytes = ref<number>();
let usageReadAt = 0;
async function readUsage() {
  if (Date.now() - usageReadAt < 5000) return;
  usageReadAt = Date.now();
  try { const days = await api.getUsageHistory(0); if (Array.isArray(days)) { lifetimeBytes.value = days.reduce((sum,d)=>sum+d.rx+d.tx,0); usage.value = days.slice(-32); usageAvailable.value = true; } }
  catch { usageAvailable.value = false; lifetimeBytes.value = undefined; }
}
let compactPosition: {x:number;y:number;screenId?:string} | undefined;
async function switchMode() {
  if (resizing.value) return;
  resizing.value = true;
  try {
    await flushSettings();
    const next = !expanded.value;
    const screen = await Window.GetScreen();
    const area = screen?.WorkArea;
    const pos = await Window.Position();
    const width = Math.min(next ? 780 : 410, area?.Width || 780);
    const height = Math.min(next ? 820 : 660, area?.Height || 820);
    if (next && pos) compactPosition = {x:pos.x,y:pos.y,screenId:screen?.ID};
    if (area && pos) {
      const currentWidth = await Window.Width() || 410, currentHeight = await Window.Height() || 660;
      const clamp = (v:number, start:number, length:number, size:number) => Math.max(start,Math.min(v,start+Math.max(0,length-size)));
      const anchor = !next && compactPosition?.screenId===screen?.ID && compactPosition ? compactPosition : pos;
      const desiredX = next && pos.x+currentWidth/2>area.X+area.Width/2 ? pos.x+currentWidth-width : anchor.x;
      const desiredY = next && pos.y+currentHeight/2>area.Y+area.Height/2 ? pos.y+currentHeight-height : anchor.y;
      if (!next) await Window.SetSize(width,height);
      await Window.SetPosition(clamp(desiredX,area.X,area.Width,width),clamp(desiredY,area.Y,area.Height,height));
    }
    if (next || !area || !pos) await Window.SetSize(width, height);
    expanded.value = next;
    if (next) { void readUsage(); }
    else if (page.value === "connections" || page.value === "statistics") page.value = "home";
  } catch (e) { showError(errorMessage(e)); }
  finally { resizing.value = false; }
}
const t = (ru:string,en:string) => language.value === "en" ? en : ru;
const settingItems = computed(() => [
  {id:"appearance", icon:Palette, title:t("Оформление","Appearance"), sub:t("Тема и язык","Theme and language")},
  {id:"connection", icon:Plug, title:t("Подключение","Connection"), sub:t("Автозапуск, поведение VPN","Startup, VPN behaviour")},
  {id:"routing", icon:Route, title:t("Маршрутизация","Routing"), sub:t("Режим работы и исключения","Mode and exclusions")},
  {id:"protocols", icon:Globe, title:t("Протоколы и компоненты","Protocols and components"), sub:"Xray, TSudoku"},
  {id:"browser", icon:Puzzle, title:t("Расширение браузера","Browser extension"), sub:"Chrome"},
  {id:"updates", icon:RefreshCw, title:t("Обновления","Updates"), sub:t("Приложение и сетевые компоненты","App and network components")},
  {id:"diagnostics", icon:FileText, title:t("Диагностика","Diagnostics"), sub:t("Журнал и проверка сети","Log and network check")},
].filter(item=>item.id!=="browser" || canInstallChrome));
const navItems = computed(() => [
  {id:"home",icon:LayoutDashboard,label:t("Обзор","Overview")},
  {id:"connections",icon:Network,label:t("Активные соединения","Active connections")},
  {id:"routing",icon:Route,label:t("Маршрутизация","Routing")},
  {id:"statistics",icon:ChartNoAxesColumn,label:t("Статистика","Statistics")},
  {id:"logs",icon:FileText,label:t("Журнал","Log")},
  {id:"settings",icon:Settings2,label:t("Настройки","Settings")},
]);
const navActive = computed(() => page.value === "servers" ? "connections" : page.value === "updates" ? "settings" : page.value === "settings" && section.value === "routing" && routingNav.value ? "routing" : page.value);
const routingNav = ref(false);
async function navigate(id:string) {
  await flushSettings();
  routingNav.value = id === "routing";
  if (id === "settings" || id === "routing") { await openSettings(); if (id === "routing") section.value = "routing"; }
  else { page.value = id as Page; if (id === "home" || id === "statistics") void readUsage(); }
}
async function openSection(id:string) {
  await flushSettings();
  if (id === "updates") page.value = "updates";
  else { section.value = id as Section; if(id==="browser") void readChromeStatus(); await nextTick(); document.querySelector("main")?.scrollTo(0,0); }
}
async function backSettings() { await flushSettings(); if (section.value !== "menu") { section.value = "menu"; routingNav.value = false; } else page.value = "home"; }
const networkResult = ref("");
const closeAllConfirm = ref(false);
async function checkNetwork() {
  await action(async () => {
    networkResult.value = "";
    await reload();
    const parts = ["Connect VPN "+appVersion.value, t("TUN","TUN")+": "+(state.value?.tunRunning ? t("активен","active") : t("не активен","inactive")), "MTU: "+(config.value?.tun.mtu || "—")];
    if (state.value?.routeSetupError) parts.push(t("Ошибка маршрута","Route error")+": "+state.value.routeSetupError);
    if (active.value) {
      const probe = await api.probeNode(active.value.id);
      if (probe) parts.push(probe.connectOk ? t("Проверка сервера","Server probe")+": "+probe.latencyMs+" ms" : (probe.error || t("Сервер недоступен","Server unavailable")));
    }
    networkResult.value = parts.join(" · ");
  });
}
async function closeConnection(id: string) {
  await action(async () => { await api.closeConnection(id); await reload(); });
}
async function closeConnections() {
  if (!running.value) return;
  if (!closeAllConfirm.value) { closeAllConfirm.value = true; return; }
  closeAllConfirm.value = false;
  await action(async()=>{ await api.closeAllConnections(); await reload(); });
}
const removeTrayHide = Events.On("main:hide-to-tray", hideToTray);
const browserHandoff = ref(false);
const removeNavigation = Events.On("main:navigate", async (event) => {
  await reload();
  if (event.data === "browser-handoff") {
    page.value = "home";
    browserHandoff.value = true;
  } else if (event.data === "settings") openSettings();
  else page.value = event.data === "servers" ? "servers" : "home";
});
const importing = ref(false),
  link = ref(""),
  name = ref(""),
  busy = ref(false),
  loading = ref(true);
const { error, show: showError, dismiss: dismissError, track: trackError } = useTransientError();
const message = ref(""),
  theme = ref("auto"),
  domains = ref(""),
  split = ref(false),
  deleteId = ref("");
const active = computed(() =>
  config.value?.nodes.find((n) => n.id === config.value?.activeNodeId),
);
const language = computed(() => config.value?.ui.language === 'en' ? 'en' : 'ru');
const english: Record<string,string> = {
  "Свернуть": "Minimize",
  "Скрыть в трей": "Hide to tray",
  "Загрузка…": "Loading…",
  "Настройки": "Settings",
  "Закрыть настройки": "Close settings",
  "Протокол": "Protocol",
  "Пожалуйста, подождите": "Please wait",
  "Соединение активно": "Connected",
  "Проверка соединения": "Checking connection",
  "Вы отключены": "Disconnected",
  "Отключить VPN": "Disconnect VPN",
  "Подключить VPN": "Connect VPN",
  "Добавьте сервер, чтобы начать": "Add a server to get started",
  "Добавить профиль": "Add profile",
  "/с": "/s",
  "VPN · всё устройство": "VPN · whole device",
  "С исключениями": "With exclusions",
  "Весь трафик": "All traffic",
  "Назад": "Back",
  "НАСТРОЙКИ": "SETTINGS",
  "ПРОФИЛИ VPN": "VPN PROFILES",
  "ЖУРНАЛ": "LOGS",
  "ВНЕШНИЙ ВИД": "APPEARANCE",
  "Система": "System",
  "Светлая": "Light",
  "Тёмная": "Dark",
  "ПОДКЛЮЧЕНИЕ": "CONNECTION",
  "Запускать вместе с Windows": "Launch with Windows",
  "Подключаться при запуске": "Connect on startup",
  "РАЗДЕЛЬНОЕ ТУННЕЛИРОВАНИЕ": "SPLIT TUNNELING",
  "Режим": "Mode",
  "Домены исключений": "Excluded domains",
  "Один домен на строку. Включая поддомены.": "One domain per line. Includes subdomains.",
  "Настройки подключения применятся с переподключением.": "Connection settings will reconnect the VPN.",
  "Сохранить настройки": "Save settings",
  "Журнал подключения": "Connection log",
  "Обновить подписку": "Refresh subscription",
  "Удалить сервер": "Delete server",
  "Удалить профиль?": "Delete profile?",
  "Отмена": "Cancel",
  "Удалить": "Delete",
  "Здесь появятся ваши профили": "Your profiles will appear here",
  "Последние события VPN-службы. Журнал может содержать адреса\n            серверов.": "Recent VPN service events. Logs may include server addresses.",
  "Событий пока нет": "No events yet",
  "Скопировать журнал": "Copy log",
  "НОВЫЙ ПРОФИЛЬ": "NEW PROFILE",
  "Закрыть": "Close",
  "Вставьте ссылку сервера.": "Paste a server link.",
  "Ссылка соединения": "Connection link",
  "Название": "Name",
  "· необязательно": "· optional",
  "Мой сервер": "My server",
  "vless://, vmess://, trojan://, tsudoku://": "vless://, vmess://, trojan://, tsudoku://",
  "Xray с xhttp · TSudoku": "Xray with xhttp · TSudoku",
  "Добавление…": "Adding…",
  "Сервер добавлен": "Server added",
  "Подписка обновлена": "Subscription updated",
  "Настройки сохранены": "Settings saved",
  "Журнал скопирован": "Log copied",
  "Нет связи с VPN-службой": "VPN service unavailable",
  "Укажите домены без https://, путей и пробелов": "Enter domains without https://, paths or spaces",
  "Некорректный домен: ": "Invalid domain: ",
  "Не удалось загрузить приложение: ": "Could not load the app: ",
  "Последние события VPN-службы. Журнал может содержать адреса серверов.": "Recent VPN service events. Logs may include server addresses.",
  "Б": "B",
  "КБ": "KB",
  "МБ": "MB"
};
const tr = (value: string) => language.value === 'en' ? (english[value] || value) : value;
async function toggleLanguage() {
  if(page.value==='settings'&&draft.value){draft.value.ui.language=language.value==='ru'?'en':'ru';config.value!.ui.language=draft.value.ui.language;scheduleSettings();return;}

  await action(async () => {
    if (!config.value) return;
    const c = JSON.parse(JSON.stringify(config.value)) as AppConfig;
    c.ui.language = language.value === 'ru' ? 'en' : 'ru';
    await api.saveConfig(c);
    config.value = c;
    if (draft.value) draft.value.ui.language = c.ui.language;
  });
}
let messageTimer: ReturnType<typeof setTimeout> | undefined;
watch(message, value=>{clearTimeout(messageTimer);if(value)messageTimer=setTimeout(()=>{message.value="";},2200);});
watch(language, value => { document.documentElement.lang = value; }, { immediate: true });
const running = computed(() => !!state.value?.running);
watch(() => state.value?.routeSetupError || (running.value ? state.value?.lastError : "") || "", value => trackError("runtime", value));
const healthy = computed(
  () =>
    running.value &&
    state.value?.coreRunning &&
    (!config.value?.tun.enabled || state.value?.tunRunning) &&
    !state.value?.routeSetupError,
);
const sample = computed(() => state.value?.traffic?.recentBandwidth?.at(-1));
let timer: ReturnType<typeof setInterval> | undefined;
let polling = false;
const media = matchMedia("(prefers-color-scheme: dark)");
function applyTheme() {
  document.documentElement.dataset.theme =
    theme.value === "auto" ? (media.matches ? "dark" : "light") : theme.value;
}
function errorMessage(e: unknown) {
  const text = e instanceof Error ? e.message : String(e);
  try {
    const parsed = JSON.parse(text);
    if (typeof parsed.message === "string") return parsed.message;
  } catch {
    /* plain errors */
  }
  return text;
}
async function action(fn: () => Promise<unknown>) {
  if (busy.value) return;
  busy.value = true;
  dismissError();
  message.value = "";
  try {
    await fn();
  } catch (e) {
    showError(errorMessage(e));
  } finally {
    busy.value = false;
  }
}
async function reload() {
  [config.value, state.value] = await Promise.all([api.getConfig(), api.getState()]);
}
async function toggle() {
  await flushSettings();
  await action(async () => {
    if (running.value) await api.stopProxy();
    else {
      try {
        await api.startProxy({ withTun: true });
      } catch (e) {
        if (!errorMessage(e).includes("CONNECT_BROWSER_VPN_ACTIVE")) throw e;
        browserHandoff.value = true;
        return;
      }
    }
    await reload();
  });
}
async function confirmBrowserHandoff() {
  browserHandoff.value = false;
  await action(async () => {
    await Call.ByName("main.App.StartProxyWithBrowserHandoff", { withTun: true });
    await reload();
  });
}
const canInstallChrome = /Windows/i.test(navigator.userAgent);
const chromeSetupPrepared = ref(false);
const chromeInstalled = ref<boolean|null>(null);
let checkingChrome=false;
async function readChromeStatus(){
  if(checkingChrome)return;
  checkingChrome=true;
  try { chromeInstalled.value = await Call.ByName("main.App.ChromeExtensionInstalled") as boolean; }
  catch { chromeInstalled.value=null; }
  finally { checkingChrome=false; }
}
async function prepareChromeExtension() {
  await action(async () => {
    await Call.ByName("main.App.PrepareChromeExtension");
    chromeSetupPrepared.value = true; void readChromeStatus();
  });
}
async function importLink() {
  await action(async () => {
    await api.importShortLink(name.value.trim(), link.value.trim());
    await reload();
    importing.value = false;
    link.value = "";
    name.value = "";
    message.value = "Сервер добавлен";
  });
}
async function select(id: string) {
  await flushSettings();
  await action(async () => {
    await api.switchNode(id);
    await reload();
    page.value = "home";
  });
}
async function remove(id: string) {
  await action(async () => {
    await api.deleteNode(id);
    deleteId.value = "";
    await reload();
  });
}
async function refresh(id: string) {
  const n = config.value?.nodes.find((n) => n.id === id);
  if (n?.sourceUrl)
    await action(async () => {
      await api.importShortLink(n.name, n.sourceUrl!);
      await reload();
      message.value = "Подписка обновлена";
    });
}
async function setTheme(value: string) {
  if(page.value==='settings'&&draft.value){draft.value.ui.theme=value;theme.value=value;applyTheme();scheduleSettings();return;}

  await action(async () => {
    if (!config.value) return;
    const c = JSON.parse(JSON.stringify(config.value)) as AppConfig;
    c.ui.theme = value;
    await api.saveConfig(c);
    config.value = c;
    theme.value = value;
    applyTheme();
  });
}
watch(page, async (_page,previous) => {
  message.value="";
  if(previous==='settings'&&settingsTimer){clearTimeout(settingsTimer);settingsTimer=undefined;settingsQueue=settingsQueue.then(()=>saveSettings());}
  await nextTick();
  window.scrollTo(0, 0);
});
watch(domains, () => {
  dismissError();
});
let settingsHydrating=false;
async function openSettings() {
  await flushSettings();
  settingsHydrating=true;
  void nextTick(()=>{settingsHydrating=false;});
  message.value = "";
  dismissError();
  const c = await api.getConfig();
  config.value = c;
  if (!c) return;
  draft.value = JSON.parse(JSON.stringify(c));
  section.value = "menu";
  split.value = c.routing.proxyMode === "pac";
  domains.value = (c.routing.customRules || "")
    .split("\n")
    .filter((s) => s.startsWith("DOMAIN-SUFFIX,"))
    .map((s) => s.split(",")[1])
    .join("\n");
  page.value = "settings";
}
let settingsQueue: Promise<void> = Promise.resolve();
let settingsTimer: ReturnType<typeof setTimeout> | undefined;
async function flushSettings() {
  if (settingsTimer) {
    clearTimeout(settingsTimer);
    settingsTimer = undefined;
    settingsQueue = settingsQueue.then(() => saveSettings());
  }
  await settingsQueue;
}
function scheduleSettings(delay = 0) {
 if(settingsTimer) clearTimeout(settingsTimer);
 settingsTimer=setTimeout(()=>{settingsTimer=undefined;settingsQueue=settingsQueue.then(()=>saveSettings());},delay);
}
watch(()=>[draft.value?.ui.launchAtLogin,draft.value?.core.autoStart,draft.value?.ui.syncBrowserRouting,split.value],(_next,previous)=>{
 if(!settingsHydrating&&page.value==='settings'&&previous&&draft.value) scheduleSettings();
});
watch(domains,()=>{if(!settingsHydrating&&page.value==='settings'&&draft.value) scheduleSettings(450);});
async function saveSettings() {
  try {
    if (!draft.value) return;
    const clean = [
      ...new Set(
        domains.value
          .split("\n")
          .map((s) => s.trim().toLowerCase())
          .filter(Boolean)
          .map((s) => {
            if (/[\s/, @*]/.test(s))
              throw new Error(tr("Укажите домены без https://, путей и пробелов"));
            const candidate = s.includes(":") && !s.startsWith("[") ? "[" + s + "]" : s;
            const parsed = new URL("https://" + candidate);
            if (parsed.port || parsed.username || parsed.password || parsed.search || parsed.hash) {
              throw new Error(tr("Некорректный домен: ") + s);
            }
            const host = parsed.hostname.replace(/\.$/, "");
            if (host.startsWith("[") && host.endsWith("]")) return host.slice(1, -1);
            if (
              host.length > 253 ||
              !host
                .split(".")
                .every((p) => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(p))
            )
              throw new Error(tr("Некорректный домен: ") + s);
            return host;
          }),
      ),
    ];
    const c = JSON.parse(JSON.stringify(config.value)) as AppConfig;
    c.ui.launchAtLogin = draft.value.ui.launchAtLogin;
    c.ui.syncBrowserRouting = draft.value.ui.syncBrowserRouting;
    c.core.autoStart = draft.value.core.autoStart;
    c.ui.theme = theme.value;
    c.ui.language = draft.value.ui.language;
    c.tun.enabled = true;
    c.routing.proxyMode = split.value ? "pac" : "global";
    c.routing.customRulesEnabled = split.value;
    c.routing.syncRevision = draft.value.routing.syncRevision;
    const otherRules = (c.routing.customRules || "").split("\n").filter(s=>s.trim()&&!/^DOMAIN-SUFFIX,[^,]+,DIRECT$/i.test(s.trim()));
    c.routing.customRules = [...otherRules,...clean.map((s) => "DOMAIN-SUFFIX," + s + ",DIRECT")].join("\n");
    if (closingToTray.value && running.value) {
      await Call.ByName("main.App.SaveConfigForNextConnection", c);
      await reload();
      return;
    }
    const reconnect =
      running.value &&
      (c.tun.enabled !== config.value?.tun.enabled ||
        c.routing.proxyMode !== config.value?.routing.proxyMode);
    if (reconnect) await api.stopProxy();
    try {
      await api.saveConfig(c);
    } catch (e) {
      if (reconnect) {
        try {
          await api.startProxy({ withTun: true });
        } catch {
          /* The original save error is shown; reload preserves current state. */
        }
      }
      throw e;
    } finally {
      await reload();
    }
    if (reconnect) {
      await api.startProxy({ withTun: true });
      await reload();
    }
    if (draft.value && config.value) draft.value.routing.syncRevision = config.value.routing.syncRevision;
    // Autosave is intentionally silent.
  } catch(e) { showError(errorMessage(e)); }
}
function bytes(n = 0) {
  return n < 1024
    ? `${Math.round(n)} ${tr("Б")}`
    : n < 1048576
      ? `${(n / 1024).toFixed(1)} ${tr("КБ")}`
      : `${(n / 1048576).toFixed(1)} ${tr("МБ")}`;
}
async function copyLogs() {
  await action(async () => {
    const logs = await api.getLogs("", 150);
    await navigator.clipboard.writeText(
      [`Connect VPN ${appVersion.value}`, ...logs.map((l) => `${l.timestamp} ${l.level} ${l.message}`)].join("\n"),
    );
    message.value = "Журнал скопирован";
  });
}
onMounted(async () => {
  media.addEventListener("change", applyTheme);
  window.addEventListener("blur", resetWindowControls);
  window.addEventListener("focus", resetWindowControls);
  try {
    await reload();
    theme.value = config.value?.ui.theme || "auto";
    applyTheme();
  } catch (e) {
    showError(tr("Не удалось загрузить приложение: ") + String(e));
  } finally {
    loading.value = false;
    await nextTick();
    // Hidden WebViews may suspend animation frames: DOM/theme readiness must
    // not depend on requestAnimationFrame or the window could stay hidden.
    await Promise.race([document.fonts.ready, new Promise(resolve=>setTimeout(resolve,3000))]);
    await Events.Emit("main:ready", { dark: document.documentElement.dataset.theme === "dark" });
  }
  void Call.ByName("main.App.GetApplicationUpdateProgress")
    .then((progress) => {
      const result = progress as {phase?:string;error?:string};
      if (result?.phase === "failed" && result.error) showError(result.error);
    })
    .catch(() => { /* regular startup errors are reported by reload */ });
  void Call.ByName("main.App.GetUpdateStatus", "app", false, false)
    .then((info) => { appVersion.value = (info as {installed:string}).installed; })
    .catch(() => { appVersion.value = "—"; });
  timer = setInterval(async () => {
    if(page.value==="settings" && section.value==="browser") void readChromeStatus();
    if (polling) return;
    polling = true;
    try {
      state.value = await api.getState();
      if (expanded.value) void readUsage();
      trackError("poll", "");
    } catch {
      trackError("poll", tr("Нет связи с VPN-службой"));
    } finally {
      polling = false;
    }
  }, 1500);
});
onBeforeUnmount(() => {
  removeNavigation();
  removeTrayHide();
  window.removeEventListener("blur", resetWindowControls);
  window.removeEventListener("focus", resetWindowControls);
  clearInterval(timer);
  clearTimeout(messageTimer);
  media.removeEventListener("change", applyTheme);
});
</script>
<template>
  <div class="app-shell" :class="{ expanded }">
    <header class="titlebar">
      <span class="wordmark">CONNECT<span class="wordmark-dot">.</span></span>
      <div class="window-actions">
        <button class="window-expand" :aria-label="expanded ? t('Компактный режим','Compact mode') : t('Расширенный режим','Expanded mode')" :disabled="resizing" @click="switchMode"><Minimize2 v-if="expanded" :size="16"/><Maximize2 v-else :size="16"/></button>
        <button class="window-minimize" :class="{ 'pointer-hover': hoveredWindowControl === 'minimize' }" @pointermove="hoveredWindowControl = 'minimize'" @pointerleave="resetWindowControls" :aria-label="tr('Свернуть')" @click="Window.Minimise()">
          <Minus :size="16" :stroke-width="1.25" /></button
        ><button class="window-close" :class="{ 'pointer-hover': hoveredWindowControl === 'close' }" @pointermove="hoveredWindowControl = 'close'" @pointerleave="resetWindowControls" :aria-label="tr('Скрыть в трей')" @click="hideToTray">
          <X :size="14" :stroke-width="1.25" />
        </button>
      </div>
    </header>
    <div v-if="loading" class="loading"> {{ tr("Загрузка…") }} </div>
    <template v-else>
      <nav v-if="!expanded && page === 'home'" class="settings-toggle-row" aria-label="Settings panel">
        <button class="icon-button settings-toggle"
          :aria-label="tr('Настройки')"
          aria-expanded="false" aria-controls="main-view"
          @click="openSettings()">
          <ChevronDown :size="20" :stroke-width="1.5" />
        </button>
      </nav>
      <div class="mode-body">
      <aside v-if="expanded" class="expanded-sidebar">
        <nav><button v-for="item in navItems" :key="item.id" :class="{selected:navActive===item.id}" :aria-current="navActive===item.id?'page':undefined" @click="navigate(item.id)"><component :is="item.icon" :size="17" :stroke-width="1.5"/>{{item.label}}</button></nav>
        <div class="sidebar-status"><span><i class="status-dot" :class="{online:healthy}"/> {{ healthy ? tr('Соединение активно') : running ? tr('Проверка соединения') : tr('Вы отключены') }}</span><small>{{active?.name || '—'}}</small></div>
      </aside>
      <div id="main-view" class="view-stack">
       <Transition name="view" :css="!closingToTray">
        <main :key="page" :class="'page-' + page">
      <div v-if="expanded" class="expanded-heading">
        <div><h1>{{page==='settings' && section!=='menu' ? settingItems.find(i=>i.id===section)?.title : page==='updates' ? t('Обновления','Updates') : page==='servers' ? t('Профили VPN','VPN profiles') : page==='connections' ? t('Активные соединения','Active connections') : navItems.find(i=>i.id===navActive)?.label}}</h1><p>{{page==='home'?t('Мониторинг подключения','Connection monitoring'):'Connect VPN'}}</p></div>
        <button class="primary" :disabled="busy || (!active && !running)" @click="toggle"><Power :size="16"/>{{running?t('Отключить','Disconnect'):t('Подключить','Connect')}}</button>
      </div>
      <MonitorPanel v-if="expanded && ['home','connections','statistics'].includes(page)" :page="page" :state="state" :active="active" :days="usage" :lifetime-bytes="lifetimeBytes" :usage-available="usageAvailable" :language="language" :busy="busy" @connections="navigate('connections')" @servers="navigate('servers')" @close-all="closeConnections" @close-connection="closeConnection" />
      <template v-else-if="page === 'home'">
        <section class="connection">
          <div class="status">
            <span class="status-dot" :class="{ online: healthy }" />{{
              busy
                ? tr("Пожалуйста, подождите")
                : healthy
                  ? tr("Соединение активно")
                  : running
                    ? tr("Проверка соединения")
                    : state?.browserVPNRunning
                      ? (language === 'en' ? 'VPN is active in Chrome' : 'VPN работает в браузере')
                      : tr("Вы отключены")
            }}
          </div>
          <button
            class="power-button"
            :class="{ connected: healthy, working: busy }"
            :disabled="busy || (!active && !running)"
            :aria-label="running ? tr('Отключить VPN') : tr('Подключить VPN')"
            @click="toggle"
          >
            <Power :size="43" :stroke-width="1.2" />
          </button>
          <p v-if="!active" class="muted"> {{ tr("Добавьте сервер, чтобы начать") }} </p>
        </section>
        <button v-if="active" class="server-card" @click="page = 'servers'">
          <ShieldCheck :size="23" :stroke-width="1.3" /><span
            class="server-details"
            ><strong>{{ active.name }}</strong
            ><small>{{ active.serverAddress }}</small></span
          ><ChevronRight :size="17" />
        </button>
        <button v-else class="server-card" @click="importing = true">
          <Plus :size="22" /><span class="server-details"
            ><strong> {{ tr("Добавить профиль") }} </strong
            ><small>Xray · TSudoku</small></span
          ><ChevronRight :size="17" />
        </button>
        <div class="traffic">
          <div>
            <ArrowDown :size="15" /><span
              >{{ bytes(sample?.rxBps) }}<small> {{ tr("/с") }} </small></span
            >
          </div>
          <span class="traffic-divider" />
          <div>
            <ArrowUp :size="15" /><span
              >{{ bytes(sample?.txBps) }}<small> {{ tr("/с") }} </small></span
            >
          </div>
        </div>
        <div class="mode-note">
          <span class="status-dot" /> {{ tr("VPN · всё устройство") }} <span>·</span
          >{{
            config?.routing.proxyMode === "pac"
              ? tr("С исключениями")
              : tr("Весь трафик")
          }}
        </div>
      </template>
      <template v-else>
        <div v-if="page !== 'settings' && page !== 'updates' && !expanded" class="page-heading">
          <button class="icon-button" :aria-label="tr('Назад')" @click="page = page === 'logs' ? 'settings' : 'home'">
            <ArrowLeft :size="18" />
          </button>
          <h1>
            {{
              page === "servers"
                  ? tr("ПРОФИЛИ VPN")
                  : tr("ЖУРНАЛ")
            }}
          </h1>
        </div>
        <UpdatesPanel v-if="page === 'updates'" :language="language" :running="running" :expanded="expanded" @back="openSettings()" />
        <template v-if="page === 'settings' && draft">
          <div v-if="!expanded || section!=='menu' && !routingNav" class="page-heading settings-heading">
            <button class="icon-button" :aria-label="section==='menu' ? tr('Закрыть настройки') : tr('Назад')" :aria-expanded="section==='menu' ? true : undefined" @click="backSettings"><ArrowLeft :size="18"/></button>
            <h1 v-if="!expanded">{{section==='menu'?tr('НАСТРОЙКИ'):settingItems.find(i=>i.id===section)?.title.toUpperCase()}}</h1>
            <span v-else>{{t('Все настройки','All settings')}}</span>
          </div>
          <div v-if="section==='menu'" class="settings-menu">
            <button v-for="item in settingItems" :key="item.id" class="settings-item" :aria-label="item.id==='updates'?t('Обновление','Updates'):item.title" @click="openSection(item.id)">
              <component :is="item.icon" :size="17" :stroke-width="1.5"/><span><strong>{{item.title}}</strong><small>{{item.sub}}</small></span><ChevronRight :size="15" :stroke-width="1.5"/>
            </button>
            <button class="connect-link" @click="openConnect" :title="'Connect VPN '+appVersion+' · Sander Stripa'">by connect.</button>
          </div>
          <section v-if="section==='appearance'" class="settings-section settings-appearance">
            <div class="appearance-heading"><h2>{{ t("ТЕМА ПРИЛОЖЕНИЯ","APP THEME") }}</h2>
            </div>
            <div class="theme-picker">
              <button
                v-for="choice in [
                  { id: 'auto', label: t('Системная','System') },
                  { id: 'light', label: tr('Светлая') },
                  { id: 'dark', label: tr('Тёмная') },
                ]"
                :key="choice.id"
                :class="{ selected: theme === choice.id }"
                :aria-pressed="theme === choice.id"
                :disabled="busy"
                @click="setTheme(choice.id)"
              >
                <span class="theme-preview" :class="choice.id" aria-hidden="true"><span class="preview-sidebar"><i/><i/><i/></span><span class="preview-power">⏻</span></span><span class="theme-label"><Check v-if="theme===choice.id" :size="12"/>{{choice.label}}</span>
              </button>
            </div>
            <div class="language-row"><span>{{t('Язык приложения','App language')}}</span>              <div class="language-picker" role="group" :aria-label="language === 'ru' ? 'Язык интерфейса' : 'Interface language'">
                <button v-for="code in ['ru','en']" :key="code" :aria-pressed="language === code" :disabled="busy" @click="language !== code && toggleLanguage()"><span class="language-radio" aria-hidden="true"/>{{code==='ru'?'Русский':'English'}}</button>
              </div>
</div>
          </section>
          <section v-if="section==='connection'" class="settings-section">
            <fieldset :disabled="busy">
              <label class="toggle-row"
                > {{ tr("Запускать вместе с Windows") }} <input
                  v-model="draft.ui.launchAtLogin"
                  type="checkbox"
                  role="switch" /><span class="switch" /></label
              ><label class="toggle-row"
                > {{ tr("Подключаться при запуске") }} <input
                  v-model="draft.core.autoStart"
                  type="checkbox"
                  role="switch" /><span class="switch"
              /></label>
            </fieldset>
          </section>
          <section v-if="section==='routing'" class="settings-section routing-settings">
            <fieldset :disabled="busy">
              <label class="field-label" for="routing"> {{ tr("Режим") }} </label
              ><ModeSelect v-model="split" :disabled="busy" :language="language" /><textarea
                v-if="split"
                v-model="domains"
                :aria-label="tr('Домены исключений')"
                placeholder="hh.ru&#10;avito.ru&#10;vk.ru"
                rows="3"
              />
              <p v-if="split" class="hint"> {{ tr("Один домен на строку. Включая поддомены.") }} </p>
            </fieldset>
          </section>
          <div v-if="expanded && section==='routing'" class="routing-rules">
            <h2>{{t('ПРАВИЛА','RULES')}}</h2><div>{{t('Системные исключения','System exceptions')}}<span>{{t('Напрямую','Direct')}}</span></div>
            <div v-if="split">{{t('Домены исключений','Excluded domains')}}<span>{{t('Напрямую','Direct')}}</span></div>
            <div>{{t('Остальной трафик','Other traffic')}}<span>{{t('Через VPN','Via VPN')}}</span></div>
          </div>
          <p v-if="running && section==='routing'" class="hint reconnect-hint"> {{ tr("Настройки подключения применятся с переподключением.") }} </p>
          <section v-if="section==='browser' && canInstallChrome" class="settings-section">
            <div class="browser-install"><div class="browser-title"><Chrome :size="19"/><div><strong>{{t('Connect для Chrome','Connect for Chrome')}}</strong><p class="hint">{{t('Подключение через прокси только внутри браузера','Proxy connection inside the browser only')}}</p></div></div><span v-if="chromeInstalled===true" class="browser-installed"><Check :size="14"/>{{t("Установлено","Installed")}}</span><button v-else class="primary wide" :disabled="busy" @click="prepareChromeExtension">
              {{ language === 'en' ? 'Install Chrome extension' : 'Установить расширение для Chrome' }}
            </button></div>
            <label class="toggle-row"><span>{{t('Синхронизация маршрутизации','Routing synchronization')}}</span><input type="checkbox" role="switch" v-model="draft.ui.syncBrowserRouting" :disabled="busy"/><span class="switch"/></label>
            <p class="hint">{{t('Объединяет списки исключений. Изменения системного VPN применяются при следующем подключении.','Merges exclusion lists. Changes to system VPN apply on next connection.')}}</p>
            <p v-if="chromeSetupPrepared" class="hint" role="status">
              {{ language === 'en'
                ? 'In Chrome, enable Developer mode, select “Load unpacked” and paste the copied folder path. If already installed from this folder, click Reload.'
                : 'В Chrome включите режим разработчика, нажмите «Загрузить распакованное расширение» и вставьте скопированный путь. Если расширение уже загружено из этой папки, нажмите «Обновить».' }}
            </p>
          </section>
          <section v-if="section==='protocols'" class="settings-section">
            <div class="component-line"><strong>Xray</strong><small>VLESS, VMess, Trojan</small></div>
            <div class="component-line"><strong>TSudoku</strong><small>2.0</small></div>
            <button class="secondary wide" @click="openSection('updates')">{{t('Управление обновлениями','Manage updates')}}</button>
          </section>
          <section v-if="section==='diagnostics'" class="settings-section">
            <button class="primary wide" :disabled="busy" @click="checkNetwork">{{t('Проверить сеть','Check network')}}</button>
            <p v-if="networkResult" class="hint" role="status">{{networkResult}}</p>
            <button class="secondary wide" :aria-label="tr('Журнал подключения')" @click="navigate('logs')">{{t('Журнал событий','Event log')}}</button>
          </section>
        </template>
        <template v-if="page === 'servers'"
          ><button v-if="expanded" class="secondary wide" @click="navigate('connections')"><ArrowLeft :size="15"/>{{t('Активные соединения','Active connections')}}</button><div class="server-list">
            <div v-for="n in config?.nodes" :key="n.id" class="node-row">
              <button
                class="node-select"
                :disabled="busy"
                @click="select(n.id)"
              >
                <span class="node-check"
                  ><Check
                    v-if="n.id === config?.activeNodeId"
                    :size="17" /></span
                ><span
                  ><strong>{{ n.name }}</strong
                  ><small>{{ (n.protocol || "unsupported").toUpperCase() }} · {{ n.serverAddress }}</small></span
                ></button
              ><button
                v-if="n.sourceUrl"
                class="icon-button"
                :disabled="busy || running"
                :aria-label="tr('Обновить подписку')"
                @click="refresh(n.id)"
              >
                <RefreshCw :size="15" /></button
              ><button
                class="icon-button"
                :disabled="busy || running"
                :aria-label="tr('Удалить сервер')"
                @click="deleteId = n.id"
              >
                <Trash2 :size="15" />
              </button>
              <div v-if="deleteId === n.id" class="delete-confirm">
                <span> {{ tr("Удалить профиль?") }} </span
                ><button @click="deleteId = ''"> {{ tr("Отмена") }} </button
                ><button :disabled="busy" @click="remove(n.id)"> {{ tr("Удалить") }} </button>
              </div>
            </div>
          </div>
          <p v-if="!config?.nodes.length" class="muted empty-text"> {{ tr("Здесь появятся ваши профили") }} </p>
          <button
            class="primary"
            :disabled="busy || running"
            @click="importing = true"
          >
            <Plus :size="16" /> {{ tr("Добавить профиль") }} </button></template
        >
        <template v-if="page === 'logs'"
          ><button v-if="expanded" class="secondary wide" :disabled="busy" @click="checkNetwork">{{t('Проверить сеть','Check network')}}</button><p v-if="networkResult" class="hint">{{networkResult}}</p><p class="hint">
            Последние события VPN-службы. Журнал может содержать адреса
            серверов.
          </p>
          <div class="logs">
            <div
              v-for="entry in state?.recentLogs?.slice(-60).reverse()"
              :key="entry.id"
            >
              <small>{{ entry.timestamp }} · {{ entry.level }}</small>
              <p>{{ entry.message }}</p>
            </div>
            <p v-if="!state?.recentLogs?.length"> {{ tr("Событий пока нет") }} </p>
          </div>
          <button class="text-row" :disabled="busy" @click="copyLogs">
            <Copy :size="15" /> {{ tr("Скопировать журнал") }} </button></template
        >
      </template>
      <div
        v-if="error && !importing"
        class="notice error"
        role="alert"
      >
        <span class="notice-symbol" aria-hidden="true">!</span><span>{{ error }}</span>
      </div>
        </main>
       </Transition>
      </div>
      </div>
    </template>
    <div v-if="closeAllConfirm" class="modal-backdrop" @click.self="closeAllConfirm=false"><section class="import-modal" role="dialog" aria-modal="true"><p>{{t('Закрыть все активные соединения?','Close all active connections?')}}</p><div class="handoff-actions"><button class="secondary" @click="closeAllConfirm=false">{{tr('Отмена')}}</button><button class="primary" @click="closeConnections">{{t('Закрыть все','Close all')}}</button></div></section></div>
    <div v-if="message" class="toast" role="status">{{ tr(message) }}</div>
    <div v-if="browserHandoff" class="modal-backdrop" @click.self="browserHandoff = false">
      <section class="import-modal" role="dialog" aria-modal="true" aria-labelledby="handoff-title"
        @keydown.esc.prevent="browserHandoff = false">
        <p id="handoff-title">
          {{ language === 'en' ? 'VPN is already running in Chrome. Switch to VPN for the whole system?' : 'VPN уже работает в браузере. Переключиться на VPN для всей системы?' }}
        </p>
        <div class="handoff-actions">
          <button class="text-row" @click="browserHandoff = false">
            {{ language === 'en' ? 'Keep as is' : 'Оставить как есть' }}
          </button>
          <button class="primary" @click="confirmBrowserHandoff">
            {{ language === 'en' ? 'Switch' : 'Переключиться' }}
          </button>
        </div>
      </section>
    </div>
    <div
      v-if="importing"
      class="modal-backdrop"
      @click.self="!busy && (importing = false)"
    >
      <section
        class="import-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="import-title"
      >
        <div class="page-heading">
          <h1 id="import-title"> {{ tr("НОВЫЙ ПРОФИЛЬ") }} </h1>
          <button
            class="icon-button"
            :disabled="busy"
            :aria-label="tr('Закрыть')"
            @click="importing = false"
          >
            <X :size="18" />
          </button>
        </div>
        <p class="muted"> {{ tr("Вставьте ссылку сервера.") }} </p>
        <form @submit.prevent="importLink">
          <label class="field-label" for="link"> {{ tr("Ссылка соединения") }} </label
          ><textarea
            id="link"
            v-model="link"
            autofocus
            :placeholder="tr('vless://, vmess://, trojan://, tsudoku://')"
            rows="4"
            required
            :disabled="busy"
            spellcheck="false"
          /><label class="field-label" for="name"
            > {{ tr("Название") }} <span class="muted"> {{ tr("· необязательно") }} </span></label
          ><input
            id="name"
            v-model="name"
            :placeholder="tr('Мой сервер')"
            maxlength="80"
            :disabled="busy"
          />
          <p class="hint"> {{ tr("Xray с xhttp · TSudoku") }} </p>
          <div v-if="error" class="notice error" role="alert"><span class="notice-symbol" aria-hidden="true">!</span><span>{{ error }}</span></div>
          <button class="primary" :disabled="busy || !link.trim()">
            {{ busy ? tr("Добавление…") : tr("Добавить профиль") }}
          </button>
        </form>
      </section>
    </div>
  </div>
</template>


<style scoped>
.handoff-actions {
  display: flex;
  gap: 12px;
  margin-top: 18px;
}
.handoff-actions > button {
  flex: 1;
  width: auto;
  min-width: 0;
  margin: 0;
  padding: 8px;
  justify-content: center;
}
</style>
