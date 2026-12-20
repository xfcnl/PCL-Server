const $ = (s) => document.querySelector(s);
const $$ = (s) => document.querySelectorAll(s);
const logEl = $('#log'), statusText = $('#status-text'), logStatus = $('#log-status');
const cmdInput = $('#cmd-input'), btnSend = $('#btn-send');
const pageTitle = $('#page-title'), titleTag = $('#title-tag');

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

/* ========== 视图路由（对应 MainViewModel 的 IsHome/IsDownload/... + Esc 回主页） ========== */
const viewTitles = { launch: '启动', download: '下载', settings: '设置', about: '关于', select: '版本选择', vsettings: '版本设置' };
let currentView = 'launch';

function showView(name) {
  currentView = name;
  $$('.view').forEach((v) => v.classList.toggle('current', v.id === 'view-' + name));
  $$('.pcl.nav').forEach((t) => t.classList.toggle('current', t.dataset.view === name));
  pageTitle.textContent = viewTitles[name] || '启动';
  titleTag.style.display = name === 'launch' ? '' : 'none';
  if (name === 'select') loadInstances();
  if (name === 'vsettings') { loadConfigForm(); loadProperties(); loadBackups(); }
  if (name === 'download' && !downloadLoaded) loadVersions();
}
$$('.pcl.nav').forEach((t) => t.addEventListener('click', () => showView(t.dataset.view)));
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') showView('launch'); });
$('#btn-versions').addEventListener('click', () => showView('select'));
$('#btn-vsettings').addEventListener('click', () => showView('vsettings'));
$('#sel-goto-vsettings').addEventListener('click', () => showView('vsettings'));
$('#sel-goto-download').addEventListener('click', () => showView('download'));

/* ========== 状态轮询 ========== */
let lastConfig = null;
async function refreshStatus() {
  try {
    const r = await api('/api/status');
    if (r.status === 401) { statusText.textContent = '访问令牌无效，请用守护进程打印的地址打开'; return; }
    if (!r.ok) throw new Error(r.status);
    const d = await r.json();
    lastConfig = d.config;
    const running = d.status === 'running';
    const stopped = d.status === 'stopped';

    $('#server-name').textContent = d.config.name || d.config.jar || 'server.jar';
    $('#server-sub').textContent = `${d.config.jar || 'server.jar'} · ${d.config.maxRamMb} MiB`;
    $('#sel-current').textContent = d.config.name || d.config.jar || '—';
    $('#st-installdir').textContent = d.config.serverDir || '（当前目录）';

    $('#btn-start').style.display = running ? 'none' : '';
    $('#btn-start').disabled = !stopped;
    $('#btn-stop-big').style.display = running || d.status === 'stopping' ? '' : 'none';
    $('#btn-stop').style.display = running || d.status === 'stopping' ? '' : 'none';

    cmdInput.disabled = !running;
    btnSend.disabled = !running;

    const stMap = { stopped: '已停止', starting: '启动中', running: '运行中', stopping: '正在停止…' };
    logStatus.textContent = stMap[d.status] || d.status;
    if (d.downloadBusy) {
      statusText.textContent = d.downloadText || '正在下载…';
    } else if (d.status === 'stopping') {
      statusText.textContent = '正在停止…';
    } else {
      statusText.textContent = running ? `运行中 · PID ${d.pid}` : '就绪';
    }
  } catch (e) {
    statusText.textContent = '守护进程未连接';
    logStatus.textContent = 'offline';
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

$('#btn-start').addEventListener('click', async () => {
  const btn = $('#btn-start');
  btn.disabled = true;
  btn.classList.add('loading');
  statusText.textContent = '正在启动…';
  const r = await api('/api/start', { method: 'POST' });
  btn.classList.remove('loading');
  if (!r.ok) {
    const d = await r.json().catch(() => ({}));
    statusText.textContent = '启动失败：' + (d.error || r.status);
  }
  refreshStatus();
});
const doStop = async () => {
  statusText.textContent = '正在停止（等待服务器保存世界）…';
  try {
    await api('/api/stop', { method: 'POST' });
  } catch (e) { /* 网络错误交给轮询展示 */ }
  refreshStatus();
};
$('#btn-stop').addEventListener('click', doStop);
$('#btn-stop-big').addEventListener('click', doStop);

/* ========== 控制台命令 ========== */
function sendCommand() {
  const cmd = cmdInput.value.trim();
  if (!cmd) return;
  cmdInput.value = '';
  api('/api/command', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ command: cmd }),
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
let es = null;
function connectLogs() {
  es = new EventSource(apiUrl('/api/logs'));
  es.addEventListener('history', (e) => {
    logBuf.length = 0;
    logEl.textContent = JSON.parse(e.data);
    if (follow) logEl.scrollTop = logEl.scrollHeight;
  });
  es.onmessage = (e) => appendLog(JSON.parse(e.data) + '\n');
  es.onerror = () => { es.close(); setTimeout(connectLogs, 2000); };
}
connectLogs();

/* ========== 下载页（CreateServerWizard） ========== */
let downloadLoaded = false;
$$('#dl-cats .lb-item').forEach((it) => it.addEventListener('click', () => {
  $$('#dl-cats .lb-item').forEach((x) => x.classList.toggle('selected', x === it));
  const cat = it.dataset.cat;
  if (cat === 'vanilla') {
    $('#dl-list').style.display = '';
    $('#dl-community').style.display = 'none';
  } else {
    $('#dl-list').style.display = 'none';
    $('#dl-community').style.display = '';
    $('#dl-community-title').textContent = { mod: 'Mod', modpack: '整合包', datapack: '数据包' }[cat];
  }
}));

async function loadVersions() {
  downloadLoaded = true;
  $('#dl-ver-status').textContent = '正在获取版本列表，请稍候…';
  $('#dl-notice').style.display = 'none';
  try {
    const r = await api('/api/versions');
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
  $('#dl-detail').style.display = '';
  $('#dl-ver-name').textContent = version;
  $('#dl-name').value = version;
  $('#dl-hint').textContent = '';
  $('#dl-eula').checked = false;
  const base = (lastConfig && lastConfig.serverDir) || 'servers';
  $('#dl-dir').value = base.replace(/[\\/]+$/, '') + '/' + version;
}
$('#dl-back').addEventListener('click', () => {
  $('#dl-detail').style.display = 'none';
  $('#dl-list').style.display = '';
});
$('#dl-name').addEventListener('input', () => {
  const base = (lastConfig && lastConfig.serverDir) || 'servers';
  const n = $('#dl-name').value.trim() || dlVersion;
  $('#dl-dir').value = base.replace(/[\\/]+$/, '') + '/' + n.replace(/[\\/:*?"<>|]/g, '_');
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
  const r = await api('/api/download', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      version: dlVersion,
      name: $('#dl-name').value.trim(),
      agreeEula: true,
      autoStart: $('#dl-autostart').checked,
    }),
  });
  const d = await r.json().catch(() => ({}));
  go.disabled = false;
  go.classList.remove('loading');
  if (r.ok) {
    $('#dl-hint').textContent = '下载已开始，进度见启动页日志与状态栏。';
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

/* ========== 设置页（PagePanelSettings，偏好存 localStorage） ========== */
const prefs = JSON.parse(localStorage.getItem('pcl-prefs') || '{}');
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
}
applyPrefs();
$$('#st-cats .lb-item').forEach((it) => it.addEventListener('click', () => {
  $$('#st-cats .lb-item').forEach((x) => x.classList.toggle('selected', x === it));
  $('#st-general').style.display = it.dataset.sec === 'general' ? '' : 'none';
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

/* ========== 版本选择页（PageSelect） ========== */
let allInstances = [];
async function loadInstances() {
  try {
    const r = await api('/api/instances');
    const d = await r.json();
    allInstances = d.instances || [];
  } catch (e) { allInstances = []; }
  renderInstances();
}
$('#sel-refresh').addEventListener('click', loadInstances);
$('#sel-search').addEventListener('input', renderInstances);
function renderInstances() {
  const q = ($('#sel-search').value || '').toLowerCase();
  const list = allInstances.filter((i) =>
    !q || (i.name || '').toLowerCase().includes(q) || (i.jar || '').toLowerCase().includes(q) ||
    (i.type || '').toLowerCase().includes(q) || (i.version || '').toLowerCase().includes(q));
  if (!list.length) {
    $('#sel-list-card').style.display = 'none';
    $('#sel-empty').style.display = '';
    $('#sel-empty-text').textContent = allInstances.length ? '没有匹配的服务器，请更换搜索条件。' : '尚未添加服务器，请先下载服务端。';
    $('#sel-goto-download').style.display = allInstances.length ? 'none' : '';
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
    b.className = 'sel-item';
    b.setAttribute('aria-label', i.name);
    b.innerHTML = `<span class="sel-name"></span>
      <span class="sel-status"></span>
      <span class="sel-meta"><span></span><span></span></span>`;
    b.querySelector('.sel-name').textContent = i.name;
    b.querySelector('.sel-status').textContent = stMap[i.status] || i.status;
    const metas = b.querySelectorAll('.sel-meta span');
    metas[0].textContent = i.type || i.jar;
    metas[1].textContent = i.version || '';
    b.addEventListener('click', () => showView('launch'));
    box.appendChild(b);
  });
}

/* ========== 版本设置页（MainWindow IsSettings） ========== */
function loadConfigForm() {
  const c = lastConfig || {};
  $('#vs-name').value = c.name || '';
  $('#vs-maxmem').value = c.maxRamMb || 2048;
  $('#vs-minmem').value = c.minRamMb || 512;
  $('#vs-jvmargs').value = c.jvmArgs || '';
  $('#vs-javapath').value = c.javaPath || '';
  $('#vs-dir').textContent = c.serverDir || '（当前目录）';
  $('#vs-notice').textContent = '';
}
$('#vs-save').addEventListener('click', async () => {
  const c = lastConfig || {};
  const body = {
    name: $('#vs-name').value.trim(),
    javaPath: $('#vs-javapath').value.trim(),
    serverDir: c.serverDir || '',
    jar: c.jar || 'server.jar',
    jvmArgs: $('#vs-jvmargs').value.trim(),
    maxRamMb: parseInt($('#vs-maxmem').value, 10) || 2048,
    minRamMb: parseInt($('#vs-minmem').value, 10) || 512,
  };
  const r = await api('/api/config', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
  const d = await r.json().catch(() => ({}));
  $('#vs-notice').textContent = r.ok ? '配置已保存。' : ('保存失败：' + (d.error || r.status));
  refreshStatus();
});

/* ---- 备份与还原 ---- */
async function loadBackups() {
  const box = $('#bk-list');
  box.innerHTML = '<div class="dim">加载中…</div>';
  try {
    const r = await api('/api/backups');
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
          body: JSON.stringify({ file: b.file, confirm: true }),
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
  const btn = $('#bk-now');
  btn.disabled = true;
  $('#bk-notice').textContent = '正在备份（运行中会先 save-off，大世界可能要一会儿）…';
  try {
    const r = await api('/api/backup', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: 'manual' }),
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
  propNotice('加载中…');
  try {
    const r = await api('/api/properties');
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
  const properties = [...$$('#props-box .prop-row input')].map((i) => ({ key: i.dataset.key, value: i.value }));
  const r = await api('/api/properties', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ properties }),
  });
  const d = await r.json().catch(() => ({}));
  statusText.textContent = r.ok ? 'server.properties 已保存' : ('保存失败：' + (d.error || r.status));
});
