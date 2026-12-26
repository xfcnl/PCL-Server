const $ = (s) => document.querySelector(s);
const $$ = (s) => document.querySelectorAll(s);
const logEl = $('#log'), statusText = $('#status-text'), logStatus = $('#log-status');
const cmdInput = $('#cmd-input'), btnSend = $('#btn-send');

/* ========== 访问令牌（daemon 启动时生成，客户端壳自动带上） ========== */
const urlParams = new URLSearchParams(location.search);
let TOKEN = sessionStorage.getItem('pcl-token') || urlParams.get('token') || '';
if (TOKEN) sessionStorage.setItem('pcl-token', TOKEN);
// 从地址栏抹掉 token，避免被历史记录/复制分享泄露
if (urlParams.has('token')) {
  urlParams.delete('token');
  const qs = urlParams.toString();
  history.replaceState(null, '', location.pathname + (qs ? '?' + qs : ''));
}
// 统一请求入口：自动附加 X-PCL-Token（自定义头可阻断跨站伪造）
function api(path, opts = {}) {
  opts.headers = Object.assign({}, opts.headers, TOKEN ? { 'X-PCL-Token': TOKEN } : {});
  return fetch(path, opts);
}
function apiUrl(path) {
  return TOKEN ? path + (path.includes('?') ? '&' : '?') + 'token=' + encodeURIComponent(TOKEN) : path;
}

/* ========== 多实例：当前实例选择 ========== */
let instances = [];                       // /api/instances 结果
let cur = localStorage.getItem('pcl-inst') || '';
let es = null;          // SSE 连接（日志流）
let logServer = null;   // 当前日志流所属实例；切换实例时重连

function curName() {
  const i = instances.find((x) => x.id === cur);
  return i ? (i.name || i.id) : '';
}
function curInst() {
  return instances.find((x) => x.id === cur) || null;
}
function setCurrent(id) {
  cur = id || '';
  localStorage.setItem('pcl-inst', cur);
  renderInstances();        // 版本选择页
  refreshStatus();          // 启动页 + 状态栏 + 顶栏标题
  if (currentView === 'vsettings') { loadConfigForm(); loadProperties(); loadBackups(); }
  if ($('#dl-mods').style.display !== 'none') { applyModLabels(); loadMods(); }
}

/* ========== 视图路由（对应 MainViewModel 的 IsHome/IsDownload/... + Esc 回主页） ========== */
const viewTitles = { launch: '启动', download: '下载', settings: '设置', about: '关于', select: '版本选择', vsettings: '版本设置' };
let currentView = 'launch';

function showView(name) {
  currentView = name;
  $$('.view').forEach((v) => v.classList.toggle('current', v.id === 'view-' + name));
  $$('.pcl.nav').forEach((t) => t.classList.toggle('current', t.dataset.view === name));
  if (name === 'select') renderInstances();
  if (name === 'vsettings') { loadConfigForm(); loadProperties(); loadBackups(); }
  if (name === 'download' && !downloadLoaded) loadVersions();
}
$$('.pcl.nav').forEach((t) => t.addEventListener('click', () => showView(t.dataset.view)));
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') showView('launch'); });
$('#btn-versions').addEventListener('click', () => showView('select'));
$('#btn-vsettings').addEventListener('click', () => showView('vsettings'));
$('#sel-goto-vsettings').addEventListener('click', () => showView('vsettings'));
$('#sel-goto-download').addEventListener('click', () => showView('download'));

/* ========== 实例列表加载（切换器 + 版本选择页共用） ========== */
async function loadInstances() {
  try {
    const r = await api('/api/instances');
    const d = await r.json();
    instances = d.instances || [];
    window._downloadBusy = !!d.downloadBusy;
    window._downloadText = d.downloadText || '';
  } catch (e) { instances = []; }
  if (!instances.some((x) => x.id === cur)) cur = instances.length ? instances[0].id : '';
  renderInstances();
  refreshStatus();
}

/* ========== 状态轮询 ========== */
let lastConfig = null;
async function refreshStatus() {
  connectLogs();   // 日志流跟着当前实例走（切换实例时重连）
  try {
    if (!cur) {
      $('#server-name').textContent = '未选择实例';
      $('#server-sub').textContent = '点击顶部「下载」创建服务器';
      $('#st-installdir').textContent = '（无）';
      $('#btn-start').style.display = '';
      $('#btn-start').disabled = true;
      $('#btn-stop-big').style.display = 'none';
      $('#btn-stop').style.display = 'none';
      cmdInput.disabled = true; btnSend.disabled = true;
      statusText.textContent = '就绪';
      logStatus.textContent = '—';
      resetResourcePanel('未选择实例');
      return;
    }
    const r = await api('/api/status?server=' + encodeURIComponent(cur));
    if (r.status === 401) { statusText.textContent = '访问令牌无效，请用守护进程打印的地址打开'; return; }
    if (!r.ok) throw new Error(r.status);
    const d = await r.json();
    lastConfig = d;
    const running = d.status === 'running';
    const stopped = d.status === 'stopped';

    $('#server-name').textContent = d.name || curName();
    $('#server-sub').textContent = `${d.type || ''} ${d.version || ''} · ${d.maxRamMb} MiB`.trim();
    $('#sel-current').textContent = d.name || '—';
    $('#st-installdir').textContent = d.directory || '（当前目录）';

    const busy = d.downloadBusy;
    $('#btn-start').style.display = running ? 'none' : '';
    $('#btn-start').disabled = !stopped || busy;
    $('#btn-stop-big').style.display = (running || d.status === 'stopping') ? '' : 'none';
    $('#btn-stop').style.display = (running || d.status === 'stopping') ? '' : 'none';

    cmdInput.disabled = !running;
    btnSend.disabled = !running;

    const stMap = { stopped: '已停止', starting: '启动中', running: '运行中', stopping: '正在停止…' };
    logStatus.textContent = stMap[d.status] || d.status;
    if (busy) {
      statusText.textContent = d.downloadText || '正在下载…';
    } else if (d.status === 'stopping') {
      statusText.textContent = '正在停止…';
    } else {
      statusText.textContent = running ? `运行中 · PID ${d.pid}` : (d.eula !== 'true' ? '就绪（未同意 EULA）' : '就绪');
    }
    updateResourcePanel(d, running);
  } catch (e) {
    statusText.textContent = '守护进程未连接';
    logStatus.textContent = 'offline';
    resetResourcePanel('守护进程未连接');
  }
}
refreshStatus();
let statusTimer = setInterval(refreshStatus, 2000);
// 页面不可见时暂停轮询，回来看见再恢复，省电省请求
document.addEventListener('visibilitychange', () => {
  if (document.hidden) {
    clearInterval(statusTimer);
    statusTimer = null;
  } else if (!statusTimer) {
    refreshStatus();
    statusTimer = setInterval(refreshStatus, 2000);
  }
});

/* ========== 资源监控（CPU / 内存 / 在线玩家）：来自 /api/status 的 stats / players ========== */
const RES_HIST_MAX = 60;   // 曲线保留最近 60 次采样（2 秒一次 → 约 2 分钟）
const resHist = { cpu: [], mem: [] };
let resInst = null;

// resetResourcePanel 清空指标与曲线，并显示提示文字（未运行 / 未选择 / 正在停止）。
function resetResourcePanel(hint) {
  resHist.cpu.length = 0;
  resHist.mem.length = 0;
  $('#res-cpu').textContent = '—';
  $('#res-mem').textContent = '—';
  $('#res-mem').removeAttribute('title');
  $('#res-players').textContent = '—';
  $('#res-player-list').textContent = hint || '未运行';
  $('#res-player-list').removeAttribute('title');
  $('#res-cpu-spark').innerHTML = '';
  $('#res-mem-spark').innerHTML = '';
}

// drawSpark 在 26px 高的 svg 里画折线 + 填充面积并标出最新点；max 是纵轴上限。
// viewBox 宽度取元素实际像素宽度（隐藏时回退 120），使横纵缩放 1:1，线宽与圆点不变形。
function drawSpark(svg, values, max) {
  if (!svg) return;
  if (!values.length) { svg.innerHTML = ''; return; }
  const W = Math.max(60, Math.round(svg.clientWidth || 120)), H = 26, PAD = 3;
  svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
  const top = Math.max(max || 0, ...values, 1e-6);
  const step = (W - PAD * 2) / (RES_HIST_MAX - 1);
  const x0 = W - PAD - (values.length - 1) * step;   // 最新点贴右，历史短时从右往左长出来
  const pts = values.map((v, i) => {
    const x = x0 + i * step;
    const clamped = Math.max(0, Math.min(top, v));
    const y = H - PAD - (clamped / top) * (H - PAD * 2);
    return [x, y];
  });
  const line = pts.map((p) => p[0].toFixed(1) + ',' + p[1].toFixed(1)).join(' ');
  const last = pts[pts.length - 1];
  const area = pts.length > 1
    ? `<polygon points="${x0.toFixed(1)},${H - PAD} ${line} ${last[0].toFixed(1)},${H - PAD}" fill="currentColor" opacity="0.14"/>`
    : '';
  svg.innerHTML = area
    + `<polyline points="${line}" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round"/>`
    + `<circle cx="${last[0].toFixed(1)}" cy="${last[1].toFixed(1)}" r="1.8" fill="currentColor"/>`;
}

function updateResourcePanel(d, running) {
  if (resInst !== cur) { resInst = cur; resHist.cpu.length = 0; resHist.mem.length = 0; }
  const st = d.stats || null;
  const players = Array.isArray(d.players) ? d.players : [];
  const count = typeof d.playerCount === 'number' ? d.playerCount : players.length;
  const listEl = $('#res-player-list');
  if (!st) {
    // 未运行，或本平台拿不到进程指标：清空曲线，仅保留状态文字
    if (running) {
      resHist.cpu.length = 0;
      resHist.mem.length = 0;
      $('#res-cpu').textContent = '—';
      $('#res-mem').textContent = '—';
      $('#res-mem').removeAttribute('title');
      $('#res-cpu-spark').innerHTML = '';
      $('#res-mem-spark').innerHTML = '';
      $('#res-players').textContent = String(count);
      listEl.textContent = players.length ? players.join('、') : '暂无玩家在线';
    } else {
      resetResourcePanel(d.status === 'stopping' ? '正在停止…' : '未运行');
    }
    return;
  }
  const cpu = Number(st.cpuPercent) || 0;
  const memMB = (Number(st.rssBytes) || 0) / 1048576;
  $('#res-cpu').textContent = cpu.toFixed(1) + '%';
  $('#res-mem').textContent = Math.round(memMB) + ' MiB' + (d.maxRamMb ? ' / ' + d.maxRamMb : '');
  $('#res-mem').title = '常驻内存（RSS）' + (d.maxRamMb ? '，JVM 上限 ' + d.maxRamMb + ' MiB' : '')
    + (st.vmsBytes ? '，虚拟内存 ' + Math.round(st.vmsBytes / 1048576) + ' MiB' : '');
  resHist.cpu.push(cpu);
  resHist.mem.push(memMB);
  if (resHist.cpu.length > RES_HIST_MAX) resHist.cpu.shift();
  if (resHist.mem.length > RES_HIST_MAX) resHist.mem.shift();
  drawSpark($('#res-cpu-spark'), resHist.cpu, Math.max(100, ...resHist.cpu));
  drawSpark($('#res-mem-spark'), resHist.mem, Math.max(Number(d.maxRamMb) || 0, ...resHist.mem, 256));
  $('#res-players').textContent = String(count);
  listEl.textContent = players.length ? players.join('、') : '暂无玩家在线';
  listEl.title = players.join('、');
}

$('#btn-start').addEventListener('click', async () => {
  if (!cur) return;
  const btn = $('#btn-start');
  btn.disabled = true;
  btn.classList.add('loading');
  statusText.textContent = '正在启动…';
  let r = await api('/api/start', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ server: cur, acceptEula: false }),
  });
  if (!r.ok) {
    const d = await r.json().catch(() => ({}));
    if (d.error && d.error.includes('EULA')) {
      if (confirm('该实例尚未同意 Minecraft EULA。\n请先阅读 https://aka.ms/MinecraftEULA，\n确认已阅读并同意后点击「确定」。')) {
        r = await api('/api/start', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ server: cur, acceptEula: true }),
        });
      }
    }
    if (!r.ok) {
      const d2 = await r.json().catch(() => ({}));
      statusText.textContent = '启动失败：' + (d2.error || r.status);
    }
  }
  btn.classList.remove('loading');
  refreshStatus();
});
const doStop = async () => {
  if (!cur) return;
  statusText.textContent = '正在停止（等待服务器保存世界）…';
  try {
    await api('/api/stop', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ server: cur }),
    });
  } catch (e) { /* 网络错误交给轮询展示 */ }
  refreshStatus();
};
$('#btn-stop').addEventListener('click', doStop);
$('#btn-stop-big').addEventListener('click', doStop);

/* ========== 控制台命令 ========== */
function sendCommand() {
  const cmd = cmdInput.value.trim();
  if (!cmd || !cur) return;
  cmdInput.value = '';
  api('/api/command', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ server: cur, command: cmd }),
  });
}
btnSend.addEventListener('click', sendCommand);
cmdInput.addEventListener('keydown', (e) => { if (e.key === 'Enter') sendCommand(); });

/* ========== 日志滚动 + SSE（rAF 批量写入 + 行数截断，防止日志多时卡顿） ========== */
const resumeBtn = $('#btn-resume');
let follow = true;
logEl.addEventListener('scroll', () => {
  const atBottom = logEl.scrollTop + logEl.clientHeight >= logEl.scrollHeight - 24;
  follow = atBottom;
  resumeBtn.style.display = atBottom ? 'none' : '';
});
resumeBtn.addEventListener('click', () => {
  follow = true;
  resumeBtn.style.display = 'none';
  logEl.scrollTop = logEl.scrollHeight;
});
const logBuf = [];
const MAX_LOG_LINES = 2000;
let logFlushPending = false;
function flushLog() {
  logFlushPending = false;
  if (!logBuf.length) return;
  const text = logBuf.join('');
  logBuf.length = 0;
  logEl.textContent += text;
  // 超过上限截断，避免 DOM 无限增长
  let lines = null;
  if (logEl.textContent.length > 400000) {
    lines = logEl.textContent.split('\n');
    if (lines.length > MAX_LOG_LINES) {
      logEl.textContent = lines.slice(-MAX_LOG_LINES).join('\n');
    }
  }
  if (follow) logEl.scrollTop = logEl.scrollHeight;
}
function appendLog(text) {
  logBuf.push(text);
  if (!logFlushPending) {
    logFlushPending = true;
    requestAnimationFrame(flushLog);
  }
}
function connectLogs() {
  if (es) { es.close(); es = null; }
  if (!cur) { logEl.textContent = ''; return; }
  if (logServer === cur) return;   // 未切换实例不重连
  logServer = cur;
  es = new EventSource(apiUrl('/api/logs?server=' + encodeURIComponent(cur)));
  es.addEventListener('history', (e) => {
    logBuf.length = 0;
    logEl.textContent = JSON.parse(e.data);
    if (follow) logEl.scrollTop = logEl.scrollHeight;
  });
  es.onmessage = (e) => appendLog(JSON.parse(e.data) + '\n');
  es.onerror = () => {
    es.close(); es = null;
    setTimeout(() => { if (logServer === cur) { logServer = null; connectLogs(); } }, 2000);
  };
}
/* ========== 下载页（CreateServerWizard，多服务端类型） ========== */
let downloadLoaded = false;
let dlType = 'Vanilla';   // 当前选中的服务端类型
$$('#dl-cats .lb-item').forEach((it) => it.addEventListener('click', () => {
  $$('#dl-cats .lb-item').forEach((x) => x.classList.toggle('selected', x === it));
  const cat = it.dataset.cat;
  if (!cat) {
    // 服务端类型分类
    dlType = it.dataset.type;
    downloadLoaded = false;   // 切类型强制重新拉版本
    $('#dl-detail').style.display = 'none';
    $('#dl-mods').style.display = 'none';
    $('#dl-list').style.display = '';
    $('#dl-community').style.display = 'none';
    loadVersions();
    showView('download');
  } else {
    $('#dl-detail').style.display = 'none';
    $('#dl-list').style.display = 'none';
    $('#dl-community').style.display = cat === 'mod' ? 'none' : '';
    $('#dl-mods').style.display = cat === 'mod' ? '' : 'none';
    $('#dl-community-title').textContent = { mod: 'Mod', modpack: '整合包', datapack: '数据包' }[cat];
    if (cat === 'mod') { applyModLabels(); loadMods(); showView('download'); }
  }
}));

async function loadVersions() {
  downloadLoaded = true;
  $('#dl-ver-status').textContent = '正在获取版本列表，请稍候…';
  $('#dl-notice').style.display = 'none';
  try {
    const r = await api('/api/versions?type=' + encodeURIComponent(dlType));
    const d = await r.json().catch(() => ({}));
    if (!r.ok) {
      $('#dl-ver-status').textContent = '';
      $('#dl-notice').style.display = '';
      $('#dl-notice .dl-notice-text').textContent = '获取版本列表失败：' + (d.error || r.status);
      return;
    }
    if (d.groups && d.groups.length) {
      renderVersionGroups(d.groups);
      $('#dl-ver-status').textContent = '';
    } else {
      $('#dl-ver-status').textContent = '';
      $('#dl-notice').style.display = '';
      $('#dl-notice .dl-notice-text').textContent = d.notice || '暂无可用版本。';
    }
  } catch (e) {
    $('#dl-ver-status').textContent = '获取失败，请检查守护进程。';
  }
}

/* ---- 安装详情（选版本 → 填信息 → 下载并创建） ---- */
let dlVersion = null;
function showDlDetail(version) {
  dlVersion = version;
  $('#dl-list').style.display = 'none';
  $('#dl-mods').style.display = 'none';
  $('#dl-detail').style.display = '';
  $('#dl-ver-name').textContent = version;
  $('#dl-type-name').textContent = dlType;
  $('#dl-name').value = version;
  $('#dl-dir').value = '';
  $('#dl-hint').textContent = '';
  $('#dl-eula').checked = false;
  const installerType = /^(forge|neoforge)$/i.test(dlType);
  const forgeNote = $('#dl-forge-note');
  if (forgeNote) {
    forgeNote.style.display = installerType ? '' : 'none';
    if (installerType) {
      forgeNote.textContent = 'Forge / NeoForge 通过官方安装器安装：需要本机有与 MC 版本匹配的 Java（1.20.5+ 需 Java 21，1.18–1.20.4 需 Java 17，1.17 需 Java 16，更早需 Java 8），安装时会自动运行安装器并下载依赖库，可能耗时数分钟。构建版本留空或 latest 时使用推荐 / 最新版本。';
    }
  }
}
$('#dl-back').addEventListener('click', () => {
  $('#dl-detail').style.display = 'none';
  $('#dl-list').style.display = '';
});
$('#dl-go').addEventListener('click', async () => {
  if (!dlVersion) return;
  // EULA 必须显式同意，守护进程不会代签
  if (!$('#dl-eula').checked) {
    $('#dl-hint').textContent = '请先勾选同意 Minecraft EULA。';
    return;
  }
  const go = $('#dl-go');
  go.disabled = true;
  go.classList.add('loading');
  const name = $('#dl-name').value.trim();
  const r = await api('/api/download', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      type: dlType,
      version: dlVersion,
      name,
      build: $('#dl-build')?.value || 'latest',
      dir: $('#dl-dir').value.trim(),
      agreeEula: true,
      autoStart: $('#dl-autostart').checked,
    }),
  });
  const d = await r.json().catch(() => ({}));
  go.disabled = false;
  go.classList.remove('loading');
  if (r.ok) {
    $('#dl-hint').textContent = '下载已开始，完成后自动注册为新实例，进度见日志。';
    await loadInstances();
    // 选中新实例（注册名与目录名一致）
    const created = instances.find((x) => x.name === (name || dlVersion));
    if (created) setCurrent(created.id);
    showView('launch');
  } else {
    $('#dl-hint').textContent = '启动下载失败：' + (d.error || r.status);
  }
});
$('#dl-refresh').addEventListener('click', loadVersions);

function renderVersionGroups(groups) {
  const box = $('#dl-groups');
  box.innerHTML = '';
  const frag = document.createDocumentFragment();
  groups.forEach((g) => {
    const card = document.createElement('div');
    card.className = 'card dl-group';
    card.innerHTML = `<button class="dl-group-head"><span></span>
      <svg viewBox="0 0 16 16"><path d="M5,3 L11,8 L5,13 Z"/></svg></button>
      <div class="dl-items"></div>`;
    card.querySelector('.dl-group-head span').textContent = g.title;
    const items = card.querySelector('.dl-items');
    const itFrag = document.createDocumentFragment();
    (g.items || []).forEach((v) => {
      const b = document.createElement('button');
      b.className = 'pcl version';
      b.innerHTML = `<span></span>${v.badge ? '<span class="badge"></span>' : ''}<span class="install-hint">安装  ›</span>`;
      b.querySelector('span').textContent = v.version;
      if (v.badge) b.querySelector('.badge').textContent = v.badge;
      b.addEventListener('click', () => showDlDetail(v.version));
      itFrag.appendChild(b);
    });
    items.appendChild(itFrag);
    card.querySelector('.dl-group-head').addEventListener('click', () => card.classList.toggle('open'));
    frag.appendChild(card);
  });
  box.appendChild(frag);
}

/* ========== 模组页（Modrinth 模组 / 插件管理，当前实例） ========== */
let modsLoaded = false;

/* 当前实例的资源类别：Paper / Purpur / Folia → 插件，Fabric / Forge / NeoForge → 模组，其余不支持 */
function modsKind() {
  const i = curInst();
  const t = String((i && i.type) || '').toLowerCase();
  if (t === 'paper' || t === 'purpur' || t === 'folia') return 'plugin';
  if (t === 'fabric' || t === 'forge' || t === 'neoforge') return 'mod';
  return '';
}

/* 按当前实例类型切换界面文案（模组 / 插件），并用实例的 MC 版本预填搜索框 */
function applyModLabels() {
  const kind = modsKind();
  const inst = curInst();
  const isPlugin = kind === 'plugin';
  const word = isPlugin ? '插件' : '模组';
  const set = (sel, text) => { const el = $(sel); if (el) el.textContent = text; };
  set('#dl-cat-mod', kind ? word : '模组');
  set('#mods-installed-title', '已安装' + word);
  set('#mods-search-title', '搜索' + word);
  const sub = $('#mods-search-sub');
  if (sub) {
    sub.textContent = kind && inst
      ? 'Modrinth 源 · 仅显示适配当前实例（' + (inst.type || '') + ' ' + (inst.version || '') + '）的' + word + '版本'
      : 'Modrinth 源 · 仅显示服务端可用的版本';
  }
  const q = $('#mods-q');
  if (q) q.placeholder = isPlugin ? '搜索插件名，例如 EssentialsX、LuckPerms' : '搜索模组名，例如 JEI、Sodium';
  const mc = $('#mods-mc');
  if (mc) {
    mc.value = inst && inst.version ? inst.version : '';
    mc.title = '默认使用当前实例版本；可改成其它版本号，多个版本用空格分隔';
  }
  const box = $('#mods-results');
  if (box) box.innerHTML = '';
}

function modsHint(msg) {
  const box = $('#mods-installed');
  box.innerHTML = '';
  const div = document.createElement('div');
  div.className = 'dim';
  div.style.padding = '10px';
  div.textContent = msg;
  box.appendChild(div);
}

async function loadMods() {
  modsLoaded = true;
  if (!cur) { modsHint('请先在「版本选择」里选中一个实例。'); return; }
  const kind = modsKind();
  if (!kind) {
    const inst = curInst();
    modsHint('当前实例（' + ((inst && inst.type) || 'Vanilla') + '）不支持模组 / 插件管理。');
    return;
  }
  const word = kind === 'plugin' ? '插件' : '模组';
  const box = $('#mods-installed');
  try {
    const r = await api('/api/mods/list?server=' + encodeURIComponent(cur));
    const d = await r.json().catch(() => ({}));
    if (!r.ok) { modsHint('读取失败：' + (d.error || r.status)); return; }
    const mods = d.mods || [];
    if (!mods.length) {
      modsHint('还没有安装' + word + '。右侧搜索后点「安装」。');
      return;
    }
    box.innerHTML = '';
    const frag = document.createDocumentFragment();
    mods.forEach((m) => {
      const it = document.createElement('div');
      it.className = 'mod-installed-item' + (m.enabled ? '' : ' off');
      it.innerHTML = `
        <span class="mod-file" title=""></span>
        <span class="badge"></span>
        <span class="mod-size"></span>
        <span class="mod-actions">
          <button class="pcl" data-act="toggle"></button>
          <button class="pcl danger" data-act="remove">删除</button>
        </span>`;
      it.querySelector('.mod-file').textContent = m.file;
      it.querySelector('.mod-file').title = m.file;
      it.querySelector('.badge').textContent = m.enabled ? '启用' : '禁用';
      it.querySelector('.mod-size').textContent = fmtSize(m.size);
      const tb = it.querySelector('[data-act=toggle]');
      tb.textContent = m.enabled ? '禁用' : '启用';
      tb.addEventListener('click', async () => {
        await apiMods('toggle', { file: m.file });
        loadMods();
      });
      it.querySelector('[data-act=remove]').addEventListener('click', async () => {
        if (!confirm('删除' + word + ' ' + m.file + '？')) return;
        await apiMods('remove', { file: m.file });
        loadMods();
      });
      frag.appendChild(it);
    });
    box.appendChild(frag);
  } catch (e) {
    modsHint('加载失败：' + e);
  }
}

async function apiMods(action, body) {
  if (!cur) { alert('请先选择一个实例'); return { ok: false }; }
  const payload = Object.assign({ server: cur }, body || {});
  const r = await api('/api/mods/' + action, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  const d = await r.json().catch(() => ({}));
  if (!r.ok) alert('失败：' + (d.error || r.status));
  return d;
}

async function searchMods() {
  const q = $('#mods-q').value.trim();
  if (!q) { $('#mods-q').focus(); return; }
  const mc = $('#mods-mc').value.trim();
  const btn = $('#mods-search-btn');
  const box = $('#mods-results');
  btn.disabled = true;
  btn.classList.add('loading');
  box.innerHTML = '<div class="dim" style="padding:12px">搜索中…</div>';
  try {
    let url = '/api/mods/search?q=' + encodeURIComponent(q);
    if (cur) url += '&server=' + encodeURIComponent(cur);
    if (mc) url += '&mc=' + encodeURIComponent(mc);
    const r = await api(url);
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || r.status);
    renderModResults(box, d.hits || []);
  } catch (e) {
    box.innerHTML = '<div class="dim" style="padding:12px">搜索失败：' + e + '</div>';
  } finally {
    btn.disabled = false;
    btn.classList.remove('loading');
  }
}

async function modVersions(projectId) {
  let url = '/api/mods/versions?project_id=' + encodeURIComponent(projectId);
  if (cur) url += '&server=' + encodeURIComponent(cur);
  const r = await api(url);
  if (!r.ok) return [];
  const d = await r.json().catch(() => ({}));
  return (d.versions || []).filter((v) => v.server_side !== 'unsupported');
}

function renderModResults(box, hits) {
  if (!hits.length) {
    box.innerHTML = '<div class="dim" style="padding:12px">没有找到匹配的' + (modsKind() === 'plugin' ? '插件' : '模组') + '。</div>';
    return;
  }
  box.innerHTML = '';
  const frag = document.createDocumentFragment();
  hits.forEach((h) => {
    const it = document.createElement('div');
    it.className = 'mod-item';
    const icon = h.icon_url ? `<img class="mod-icon" src="${h.icon_url}" alt="" loading="lazy">` : '<div class="mod-icon noimg"></div>';
    it.innerHTML = `
      ${icon}
      <div class="mod-info">
        <div class="mod-title"><span class="mod-name"></span><span class="badge"></span></div>
        <div class="mod-desc"></div>
        <div class="mod-vers"><button class="pcl highlight" data-install>安装</button><span class="dim mod-ver-hint">点安装后选版本</span></div>
      </div>`;
    it.querySelector('.mod-name').textContent = h.title;
    it.querySelector('.badge').textContent = fmtSizeNum(h.downloads) + ' 下载';
    it.querySelector('.mod-desc').textContent = h.description || '';
    const btn = it.querySelector('[data-install]');
    btn.addEventListener('click', async () => {
      btn.disabled = true;
      btn.classList.add('loading');
      try {
        const vers = await modVersions(h.id);
        const word = modsKind() === 'plugin' ? '插件' : '模组';
        if (!vers.length) { alert('该' + word + '没有适配当前实例的可用版本。'); return; }
        let versionId;
        if (vers.length === 1) {
          versionId = vers[0].id;
        } else {
          const mcF = $('#mods-mc').value.trim();
          const sameMc = vers.filter((v) => (v.game_versions || []).includes(mcF));
          const pool = sameMc.length ? sameMc : vers;
          const pick = prompt('选择版本（' + h.title + '）：\n' + pool.slice(0, 8).map((v, i) => (i + 1) + '. ' + v.version_number + (v.game_versions && v.game_versions.length ? ' [MC ' + v.game_versions.slice(-3).join('/') + ']' : '')).join('\n'), '1');
          const idx = parseInt(pick, 10) - 1;
          if (isNaN(idx) || idx < 0 || idx >= pool.length) return;
          versionId = pool[idx].id;
        }
        const d = await apiMods('install', { project_id: h.id, version_id: versionId });
        if (d && d.ok === false) return;
        loadMods();
      } finally {
        btn.disabled = false;
        btn.classList.remove('loading');
      }
    });
    frag.appendChild(it);
  });
  box.appendChild(frag);
}

function fmtSize(n) {
  if (n == null) return '';
  if (n < 1024) return n + ' B';
  if (n < 1048576) return (n / 1024).toFixed(1) + ' KB';
  return (n / 1048576).toFixed(1) + ' MB';
}
function fmtSizeNum(n) {
  if (n == null) return '';
  if (n < 1000) return String(n);
  if (n < 1000000) return (n / 1000).toFixed(1) + 'k';
  return (n / 1000000).toFixed(1) + 'M';
}

$('#mods-search-btn').addEventListener('click', searchMods);
$('#mods-q').addEventListener('keydown', (e) => { if (e.key === 'Enter') searchMods(); });

/* ========== 设置页（PagePanelSettings，偏好存 localStorage） ========== */
const prefs = JSON.parse(localStorage.getItem('pcl-prefs') || '{}');
// 界面配色仅蓝色系（遵循《PCL 存储库合理使用指南》第五条，不做多色/赞助解锁类主题）
const THEMES = ['blue', 'sky', 'deep'];
function applyTheme(theme) {
  const t = THEMES.includes(theme) ? theme : 'blue';
  if (t === 'blue') delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = t;
  $$('#theme-swatches .theme-swatch').forEach((b) => b.classList.toggle('selected', b.dataset.theme === t));
}
function applyPrefs() {
  const wrap = prefs.wrapLog !== false;
  logEl.classList.toggle('nowrap', !wrap);
  const fs = prefs.consoleFontSize || 13;
  logEl.style.fontSize = fs + 'px';
  $('#st-wrap').checked = wrap;
  $('#st-fontsize').value = fs;
  $('#st-fontsize-val').textContent = fs;
  $('#st-preview').style.fontSize = fs + 'px';
  $('#st-remember').checked = !!prefs.rememberServer;
  applyTheme(prefs.theme || 'blue');
}
applyPrefs();
$$('#theme-swatches .theme-swatch').forEach((b) => b.addEventListener('click', () => {
  prefs.theme = b.dataset.theme;
  localStorage.setItem('pcl-prefs', JSON.stringify(prefs));
  applyTheme(prefs.theme);
  $('#st-notice').textContent = '主题色已切换。';
}));
$$('#st-cats .lb-item').forEach((it) => it.addEventListener('click', () => {
  $$('#st-cats .lb-item').forEach((x) => x.classList.toggle('selected', x === it));
  $('#st-general').style.display = it.dataset.sec === 'general' ? '' : 'none';
  $('#st-appearance').style.display = it.dataset.sec === 'appearance' ? '' : 'none';
  $('#st-console').style.display = it.dataset.sec === 'console' ? '' : 'none';
}));
$('#st-fontsize').addEventListener('input', () => {
  $('#st-fontsize-val').textContent = $('#st-fontsize').value;
  $('#st-preview').style.fontSize = $('#st-fontsize').value + 'px';
});
$('#st-save').addEventListener('click', () => {
  prefs.wrapLog = $('#st-wrap').checked;
  prefs.consoleFontSize = parseInt($('#st-fontsize').value, 10);
  prefs.rememberServer = $('#st-remember').checked;
  localStorage.setItem('pcl-prefs', JSON.stringify(prefs));
  applyPrefs();
  $('#st-notice').textContent = '设置已保存。';
});
$('#st-reset').addEventListener('click', () => {
  localStorage.removeItem('pcl-prefs');
  Object.keys(prefs).forEach((k) => delete prefs[k]);
  applyPrefs();
  $('#st-notice').textContent = '已恢复默认。';
});

/* ========== 版本选择页（PageSelect）：真实多实例列表 ========== */
function renderInstances() {
  const q = ($('#sel-search')?.value || '').toLowerCase();
  const list = instances.filter((i) =>
    !q || (i.name || '').toLowerCase().includes(q) || (i.directory || '').toLowerCase().includes(q) ||
    (i.type || '').toLowerCase().includes(q) || (i.version || '').toLowerCase().includes(q));
  if (!list.length) {
    $('#sel-list-card').style.display = 'none';
    $('#sel-empty').style.display = '';
    $('#sel-empty-text').textContent = instances.length ? '没有匹配的服务器，请更换搜索条件。' : '尚未添加服务器，请先下载服务端。';
    $('#sel-goto-download').style.display = instances.length ? 'none' : '';
    return;
  }
  $('#sel-empty').style.display = 'none';
  $('#sel-list-card').style.display = '';
  $('#sel-count').textContent = `服务器列表 (${list.length})`;
  const box = $('#sel-list');
  box.innerHTML = '';
  const stMap = { stopped: '已停止', starting: '启动中', running: '运行中', stopping: '正在停止' };
  list.forEach((i) => {
    const b = document.createElement('button');
    b.className = 'sel-item' + (i.id === cur ? ' current' : '');
    b.setAttribute('aria-label', i.name);
    b.innerHTML = `<span class="sel-name"></span>
      <span class="sel-status"></span>
      <span class="sel-meta"><span></span><span></span></span>`;
    b.querySelector('.sel-name').textContent = i.name + (i.id === cur ? '（当前）' : '');
    b.querySelector('.sel-status').textContent = stMap[i.status] || i.status;
    const metas = b.querySelectorAll('.sel-meta span');
    metas[0].textContent = `${i.type || 'Vanilla'} ${i.version || ''}`.trim();
    metas[1].textContent = i.directory || '';
    b.addEventListener('click', () => { setCurrent(i.id); showView('launch'); });
    box.appendChild(b);
  });
}
$('#sel-refresh').addEventListener('click', loadInstances);
$('#sel-search')?.addEventListener('input', renderInstances);

/* ========== 版本设置页（当前实例） ========== */
function loadConfigForm() {
  if (!cur) { $('#vs-notice').textContent = '未选择实例。'; return; }
  api('/api/config?server=' + encodeURIComponent(cur))
    .then((r) => r.json())
    .then((d) => {
      if (!d.ok) { $('#vs-notice').textContent = d.error || '读取失败'; return; }
      const c = d.config;
      $('#vs-name').value = c.name || '';
      $('#vs-maxmem').value = c.maxRamMb || 2048;
      $('#vs-minmem').value = c.minRamMb || 512;
      $('#vs-jvmargs').value = c.jvmArgs || '';
      $('#vs-javapath').value = c.javaPath || '';
      $('#vs-dir').textContent = `${c.type || ''} ${c.version || ''} · `.trim() + (c.serverDir || '（当前目录）');
      $('#vs-notice').textContent = '';
      loadJavaEnv(false);
    })
    .catch(() => { $('#vs-notice').textContent = '守护进程未连接。'; });
}

/* ---- Java 环境（检测 / 版本匹配 / 自动下载，后端 /api/java） ---- */
let javaInfo = null;
async function loadJavaEnv(refresh) {
  const box = $('#vs-java-list');
  if (!box) return;
  if (refresh) box.innerHTML = '<div class="dim">正在重新检测…</div>';
  try {
    let url = '/api/java';
    const qs = [];
    if (cur) qs.push('server=' + encodeURIComponent(cur));
    if (refresh) qs.push('refresh=1');
    if (qs.length) url += '?' + qs.join('&');
    const r = await api(url);
    const d = await r.json().catch(() => ({}));
    if (!r.ok || d.ok !== 'true') { box.innerHTML = ''; dimText(box, d.error || ('读取失败 ' + r.status)); return; }
    javaInfo = d;
    renderJavaEnv(d);
  } catch (e) { box.innerHTML = ''; dimText(box, '守护进程未连接。'); }
}

function renderJavaEnv(d) {
  const info = $('#vs-java-info');
  const box = $('#vs-java-list');
  const btn = $('#vs-java-install');
  const req = d.required || 0;
  const label = d.requiredLabel || (req ? ('Java ' + req) : '');
  let head;
  if (req) {
    head = '当前实例需要 ' + label + '：' + (d.selected
      ? ('已匹配 ' + d.selected)
      : (d.downloadBusy ? ('尚未找到，' + (d.downloadText || '正在下载…')) : '尚未找到，可点击右侧按钮自动下载'));
  } else {
    head = '未选择实例：显示本机检测到的全部 Java。';
  }
  if (d.downloadBusy && d.downloadText) head += ' · ' + d.downloadText;
  if (info) info.textContent = head;
  if (btn) {
    if (req) {
      btn.style.display = '';
      btn.textContent = '下载 ' + label;
      btn.dataset.major = String(req);
      btn.disabled = !!d.downloadBusy;
    } else {
      btn.style.display = 'none';
      btn.disabled = false;
    }
  }
  box.innerHTML = '';
  const list = d.installs || [];
  if (!list.length) {
    dimText(box, '没有检测到 Java。' + (req ? '可点击右上方「下载 ' + label + '」自动安装到托管目录。' : ''));
    return;
  }
  list.forEach((j) => {
    const row = document.createElement('div');
    row.className = 'row-between java-row';
    const text = document.createElement('span');
    text.className = 'wrap';
    text.textContent = (j.vendor ? j.vendor + ' ' : '') + j.version + (j.managed ? '（自动下载）' : '') + ' · ' + j.path;
    const act = document.createElement('span');
    const badge = document.createElement('span');
    badge.className = 'dim';
    badge.style.marginRight = '6px';
    if (req) {
      badge.textContent = j.major === req ? '✓ 匹配' : (j.major > req ? '高于要求' : '版本过低');
    }
    const use = document.createElement('button');
    use.className = 'pcl';
    use.textContent = '填入路径';
    use.title = '把此 Java 的路径填入上方「Java 可执行文件」';
    use.addEventListener('click', () => {
      $('#vs-javapath').value = j.path;
      $('#vs-javapath').focus();
    });
    act.appendChild(badge);
    act.appendChild(use);
    row.appendChild(text);
    row.appendChild(act);
    box.appendChild(row);
  });
}

$('#vs-java-refresh')?.addEventListener('click', () => loadJavaEnv(true));
$('#vs-java-install')?.addEventListener('click', async () => {
  const btn = $('#vs-java-install');
  const major = parseInt(btn.dataset.major || '0', 10);
  if (!major) return;
  btn.disabled = true;
  const r = await api('/api/java/install', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ major }),
  });
  const d = await r.json().catch(() => ({}));
  if (!r.ok) {
    $('#vs-java-info').textContent = '下载失败：' + (d.error || r.status);
    btn.disabled = false;
    return;
  }
  // 轮询进度，直到后台任务结束
  const timer = setInterval(async () => {
    await loadJavaEnv(false);
    if (!javaInfo || !javaInfo.downloadBusy) {
      clearInterval(timer);
      await loadJavaEnv(true);
    }
  }, 1500);
});
$('#vs-save').addEventListener('click', async () => {
  if (!cur) { $('#vs-notice').textContent = '未选择实例。'; return; }
  const body = {
    server: cur,
    name: $('#vs-name').value.trim(),
    javaPath: $('#vs-javapath').value.trim(),
    jvmArgs: $('#vs-jvmargs').value.trim(),
    maxRamMb: parseInt($('#vs-maxmem').value, 10) || 2048,
    minRamMb: parseInt($('#vs-minmem').value, 10) || 512,
  };
  const r = await api('/api/config', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
  const d = await r.json().catch(() => ({}));
  $('#vs-notice').textContent = r.ok ? '配置已保存（重启后生效）。' : ('保存失败：' + (d.error || r.status));
  loadInstances();
});

/* ---- 备份与还原（当前实例） ---- */
async function loadBackups() {
  const box = $('#bk-list');
  if (!cur) { box.innerHTML = ''; dimText(box, '未选择实例。'); return; }
  box.innerHTML = '<div class="dim">加载中…</div>';
  try {
    const r = await api('/api/backups?server=' + encodeURIComponent(cur));
    const d = await r.json().catch(() => ({}));
    if (!r.ok) { box.innerHTML = ''; dimText(box, d.error || '读取失败'); return; }
    box.innerHTML = '';
    if (!d.backups || !d.backups.length) { dimText(box, '（还没有备份）'); return; }
    d.backups.forEach((b) => {
      const row = document.createElement('div');
      row.className = 'row-between';
      row.style.marginTop = '4px';
      const label = document.createElement('span');
      label.textContent = `${b.file} · ${b.sizeMb.toFixed(1)} MB · ${b.created}`;
      label.style.wordBreak = 'break-all';
      const btn = document.createElement('button');
      btn.className = 'pcl';
      btn.textContent = '还原';
      btn.addEventListener('click', async () => {
        if (!confirm(`还原「${b.file}」会覆盖当前世界文件（会自动先做保护性备份），确定？`)) return;
        $('#bk-notice').textContent = '正在还原…';
        const rr = await api('/api/restore', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ server: cur, file: b.file, confirm: true }),
        });
        const dd = await rr.json().catch(() => ({}));
        $('#bk-notice').textContent = rr.ok ? `已还原 ${dd.restored} 个文件。` : ('还原失败：' + (dd.error || rr.status));
        loadBackups();
      });
      row.appendChild(label); row.appendChild(btn);
      box.appendChild(row);
    });
  } catch (e) { box.innerHTML = ''; dimText(box, '守护进程未连接。'); }
}
function dimText(box, msg) {
  const div = document.createElement('div');
  div.className = 'dim';
  div.textContent = msg;
  box.appendChild(div);
}
$('#bk-now').addEventListener('click', async () => {
  if (!cur) { $('#bk-notice').textContent = '未选择实例。'; return; }
  const btn = $('#bk-now');
  btn.disabled = true;
  $('#bk-notice').textContent = '正在备份（运行中会先 save-off，大世界可能要一会儿）…';
  try {
    const r = await api('/api/backup', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ server: cur, name: 'manual' }),
    });
    const d = await r.json().catch(() => ({}));
    $('#bk-notice').textContent = r.ok
      ? `备份完成：${d.backup.file}（${d.backup.sizeMb.toFixed(1)} MB）`
      : ('备份失败：' + (d.error || r.status));
  } catch (e) { $('#bk-notice').textContent = '备份失败：守护进程未连接。'; }
  btn.disabled = false;
  loadBackups();
});

/* ---- server.properties 编辑器（错误信息一律 textContent，防注入） ---- */
function propNotice(msg) {
  const box = $('#props-box');
  box.innerHTML = '';
  const div = document.createElement('div');
  div.className = 'dim';
  div.textContent = msg;
  box.appendChild(div);
}
async function loadProperties() {
  if (!cur) { propNotice('未选择实例。'); return; }
  propNotice('加载中…');
  try {
    const r = await api('/api/properties?server=' + encodeURIComponent(cur));
    const d = await r.json().catch(() => ({}));
    if (!r.ok) { propNotice(d.error || '读取失败'); return; }
    if (!d.properties || !d.properties.length) { propNotice('（空）'); return; }
    const box = $('#props-box');
    box.innerHTML = '';
    d.properties.forEach((p) => {
      const row = document.createElement('div');
      row.className = 'prop-row';
      row.innerHTML = `<span class="prop-key" title=""></span><input class="textbox" type="text">`;
      const key = row.querySelector('.prop-key');
      key.textContent = p.key; key.title = p.key;
      row.querySelector('input').value = p.value;
      row.querySelector('input').dataset.key = p.key;
      box.appendChild(row);
    });
  } catch (e) { propNotice('守护进程未连接。'); }
}
$('#props-reload').addEventListener('click', loadProperties);
$('#props-save').addEventListener('click', async () => {
  if (!cur) { statusText.textContent = '未选择实例'; return; }
  const properties = [...$$('#props-box .prop-row input')].map((i) => ({ key: i.dataset.key, value: i.value }));
  const r = await api('/api/properties', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ server: cur, properties }),
  });
  const d = await r.json().catch(() => ({}));
  statusText.textContent = r.ok ? 'server.properties 已保存' : ('保存失败：' + (d.error || r.status));
});

/* 启动页实例名可点击 → 版本选择页（快捷切换入口） */
$('#server-name').addEventListener('click', () => showView('select'));
$('#server-name').style.cursor = 'pointer';
$('#server-name').title = '点击切换实例';

/* ========== 初始化 ========== */
loadInstances();
