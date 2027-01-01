(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  // Token arrives in the URL fragment (never sent to the server or Referer),
  // then is moved into sessionStorage and stripped from the address bar.
  const hashParams = new URLSearchParams(location.hash.replace(/^#/, ''));
  const queryParams = new URLSearchParams(location.search);
  let token = hashParams.get('token') || queryParams.get('token') || sessionStorage.getItem('bilidl_token') || '';
  if (token) {
    sessionStorage.setItem('bilidl_token', token);
    if (location.hash || queryParams.has('token')) {
      history.replaceState(null, '', location.pathname);
    }
  }

  const STATIC_QUALITIES = [
    ['8k', '8K 超高清 · qn 127'],
    ['dolby', '杜比视界 · qn 126'],
    ['hdr', 'HDR 真彩 · qn 125'],
    ['sdr', 'SDR 增强 · qn 122'],
    ['4k', '4K 超高清 · qn 120'],
    ['1080p60', '1080P 60帧 · qn 116'],
    ['1080p+', '1080P 高码率 · qn 112'],
    ['1080p', '1080P 高清 · qn 80'],
    ['720p60', '720P 60帧 · qn 74'],
    ['720p', '720P 高清 · qn 64'],
    ['480p', '480P 标清 · qn 32'],
    ['360p', '360P 流畅 · qn 16'],
    ['240p', '240P 极速 · qn 6'],
  ];

  const state = {
    boot: null,
    view: 'download',
    status: null,
    accounts: [],
    accountBusy: false,
    info: null,
    formats: null,
    targetQueried: '',
    queryBusy: false,
    jobs: new Map(),
    selectedJobId: '',
    logLoadSeq: 0,
    finishedJobs: new Set(),
    qrId: null,
    qrTimer: null,
    qrPolling: false,
    qrBatch: { active: false, total: 0, done: 0, failed: 0, delay: 3000, nextTimer: null, waiting: false },
    sms: { runId: 0, phone: '', cid: 86, captcha: null, captchaKey: '', scriptPromise: null },
    smsBatch: { active: false, total: 0, done: 0, failed: 0, delay: 3000, timer: null, waiting: false },
    batchTab: 'qr',
    batchCookieFiles: [],
    clipboard: { lastText: '', pending: [], dismissed: '', timer: null, unavailable: false },
    subs: [],
    subAddBusy: false,
    subCheckBusy: new Set(),
    subRefreshTimer: null,
    previewTimer: null,
    toastTimer: null,
    logTab: 'log',
    starting: false,
    liveMode: false,
    preLiveVideo: null,
    avatarSeq: 0,
    episodeAnchor: 0,
    settings: null,
    settingsDefaults: null,
    settingsPath: '',
    settingsSection: 'general',
    taskDefaults: null,
    liveResidues: [],
    liveResidueSelected: new Set(),
    liveResidueBusy: false,
    liveResidueError: '',
    announcementSha: '',
    updateInfo: null,
    updatePlan: null,
    updateStep: 'idle',
    updateFailed: false,
    updateTimer: null,
  };

  function escHTML(value) {
    return String(value == null ? '' : value).replace(/[&<>"']/g, (ch) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
    }[ch]));
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ 'X-Bilidl-Token': token }, opts.headers || {});
    let body = opts.body;
    if (body && typeof body !== 'string') {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(body);
    }
    const res = await fetch(path, { ...opts, headers, body });
    let data = null;
    try { data = await res.json(); } catch (_) { /* ignore */ }
    if (!res.ok) {
      const msg = data && data.error ? data.error : `请求失败（HTTP ${res.status}）`;
      const err = new Error(msg);
      err.status = res.status;
      err.data = data || {};
      throw err;
    }
    return data;
  }

  function toast(message, isError = false) {
    const el = $('toast');
    el.textContent = message;
    el.classList.toggle('error', isError);
    el.classList.remove('hidden');
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => el.classList.add('hidden'), 2800);
  }


  /* ---------- announcement & markdown ---------- */

  function safeAnnouncementUrl(raw) {
    const s = String(raw || '').trim();
    if (!/^https?:\/\//i.test(s)) return '';
    try {
      const u = new URL(s);
      if (u.protocol !== 'http:' && u.protocol !== 'https:') return '';
      return u.href;
    } catch (_) { return ''; }
  }

  // Release pages and update assets must point only at this project's GitHub
  // repository (directly, or wrapped by the configured GitHub mirror).
  function safeUpdateHref(raw) {
    const s = safeAnnouncementUrl(raw);
    if (!s) return '';
    const mirror = 'https://v4.gh-proxy.org/';
    let target = s;
    if (s.startsWith(mirror)) target = s.slice(mirror.length);
    try {
      const u = new URL(target);
      if (u.protocol !== 'https:' || u.hostname !== 'github.com') return '';
      if (!/^\/NNNH-code\/bili-dl\/releases\//.test(u.pathname)) return '';
      return s;
    } catch (_) { return ''; }
  }

  function renderInlineMarkdown(raw) {
    const text = String(raw == null ? '' : raw);
    let out = '';
    let i = 0;
    const appendText = (chunk) => { out += escHTML(chunk); };
    while (i < text.length) {
      const ch = text[i];
      if (ch === '\\' && i + 1 < text.length) { appendText(text[i + 1]); i += 2; continue; }
      if (ch === '`') {
        const end = text.indexOf('`', i + 1);
        if (end > i) { out += '<code>' + escHTML(text.slice(i + 1, end)) + '</code>'; i = end + 1; continue; }
      }
      if (text.startsWith('**', i)) {
        const end = text.indexOf('**', i + 2);
        if (end > i + 2) { out += '<strong>' + renderInlineMarkdown(text.slice(i + 2, end)) + '</strong>'; i = end + 2; continue; }
      }
      if (text.startsWith('~~', i)) {
        const end = text.indexOf('~~', i + 2);
        if (end > i + 2) { out += '<del>' + renderInlineMarkdown(text.slice(i + 2, end)) + '</del>'; i = end + 2; continue; }
      }
      if (ch === '*') {
        const end = text.indexOf('*', i + 1);
        if (end > i + 1 && text[i + 1] !== ' ' && text[end - 1] !== ' ') {
          out += '<em>' + renderInlineMarkdown(text.slice(i + 1, end)) + '</em>'; i = end + 1; continue;
        }
      }
      if (ch === '[') {
        const m = /^\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/.exec(text.slice(i));
        if (m) {
          const url = safeAnnouncementUrl(m[2]);
          const label = renderInlineMarkdown(m[1]);
          out += url ? '<a href="' + escHTML(url) + '" target="_blank" rel="noopener noreferrer">' + label + '</a>' : label;
          i += m[0].length; continue;
        }
      }
      if (ch === '<') {
        const m = /^<(https?:\/\/[^>\s]+)>/i.exec(text.slice(i));
        if (m) {
          const url = safeAnnouncementUrl(m[1]);
          if (url) {
            out += '<a href="' + escHTML(url) + '" target="_blank" rel="noopener noreferrer">' + escHTML(m[1]) + '</a>';
            i += m[0].length; continue;
          }
        }
      }
      appendText(ch);
      i += 1;
    }
    return out;
  }

  function renderMarkdown(md) {
    const lines = String(md || '').replace(/\r\n?/g, '\n').split('\n');
    const out = [];
    let para = [];
    let quote = [];
    let listType = '';
    let inCode = false;
    let codeLang = '';
    let code = [];

    const flushPara = () => {
      if (!para.length) return;
      out.push('<p>' + renderInlineMarkdown(para.join('\n')).replace(/\n/g, '<br>') + '</p>');
      para = [];
    };
    const flushQuote = () => {
      if (!quote.length) return;
      out.push('<blockquote>' + quote.map((l) => renderInlineMarkdown(l)).join('<br>') + '</blockquote>');
      quote = [];
    };
    const flushList = () => {
      if (!listType) return;
      out.push('</' + listType + '>');
      listType = '';
    };
    const flushAll = () => { flushPara(); flushQuote(); flushList(); };

    for (const line of lines) {
      if (inCode) {
        if (/^\s*```/.test(line)) {
          out.push('<pre><code' + (codeLang ? ' class="lang-' + escHTML(codeLang) + '"' : '') + '>' + escHTML(code.join('\n')) + '</code></pre>');
          code = []; codeLang = ''; inCode = false;
        } else {
          code.push(line);
        }
        continue;
      }
      const fence = /^\s*```([\w+-]*)\s*$/.exec(line);
      if (fence) { flushAll(); inCode = true; codeLang = fence[1] || ''; code = []; continue; }
      if (!line.trim()) { flushAll(); continue; }

      const heading = /^(#{1,6})\s+(.*)$/.exec(line.trim());
      if (heading) {
        flushAll();
        const n = heading[1].length;
        const title = heading[2].replace(/\s+#+\s*$/, '');
        out.push('<h' + n + '>' + renderInlineMarkdown(title) + '</h' + n + '>');
        continue;
      }
      if (/^\s*(?:-{3,}|\*{3,}|_{3,})\s*$/.test(line)) { flushAll(); out.push('<hr>'); continue; }

      const quoteM = /^\s*>\s?(.*)$/.exec(line);
      if (quoteM) { flushPara(); flushList(); quote.push(quoteM[1]); continue; }

      const listM = /^\s*([-*+]|\d+\.)\s+(.*)$/.exec(line);
      if (listM) {
        flushPara(); flushQuote();
        const ordered = /^\d+\.$/.test(listM[1]);
        const want = ordered ? 'ol' : 'ul';
        if (listType !== want) { flushList(); out.push('<' + want + '>'); listType = want; }
        out.push('<li>' + renderInlineMarkdown(listM[2]) + '</li>');
        continue;
      }
      flushList(); flushQuote();
      para.push(line.trim());
    }
    if (inCode) out.push('<pre><code>' + escHTML(code.join('\n')) + '</code></pre>');
    flushAll();
    return out.join('\n');
  }

  function stripUpdateMarkers(notes) {
    return String(notes || '').replace(/^[ \t]*<!--\s*bili-dl:(?:force|manual)-update\s*-->[ \t]*$/gim, '').trim();
  }

  function updateIsForce() {
    return !!(state.updateInfo && state.updateInfo.force_update);
  }

  function updateIsAuto() {
    return !!(state.updatePlan && state.updatePlan.auto_update);
  }

  function setUpdateStatus(text, isError) {
    const el = $('update-status');
    if (!el) return;
    el.textContent = text || '';
    el.classList.toggle('hidden', !text);
    el.classList.toggle('error', !!isError);
  }

  function setUpdateProgress(percent, visible) {
    const box = $('update-progress');
    const bar = $('update-progress-bar');
    if (!box || !bar) return;
    box.classList.toggle('hidden', !visible);
    if (!visible) {
      bar.style.marginLeft = '';
      bar.style.width = '0%';
      bar.classList.remove('indeterminate');
      return;
    }
    if (typeof percent !== 'number' || percent < 0) {
      bar.classList.add('indeterminate');
      bar.style.width = '35%';
      bar.style.marginLeft = '';
      return;
    }
    bar.classList.remove('indeterminate');
    bar.style.marginLeft = '';
    bar.style.width = Math.max(0, Math.min(100, percent)) + '%';
  }

  function refreshUpdateButton() {
    const btn = $('update-go-btn');
    if (!btn) return;
    const info = state.updateInfo;
    if (!info) { btn.textContent = '更新'; btn.disabled = false; return; }
    if (state.updateStep === 'downloading') {
      const pct = state.updatePlan && state.updatePlan._progress;
      btn.textContent = (typeof pct === 'number' && pct >= 0) ? `下载中 ${Math.floor(pct)}%` : '下载中…';
      btn.disabled = true;
    } else if (state.updateStep === 'applying') {
      btn.textContent = '正在重启…';
      btn.disabled = true;
    } else if (state.updateStep === 'ready') {
      btn.textContent = '重启并安装';
      btn.disabled = false;
    } else if (updateIsAuto()) {
      btn.textContent = state.updateFailed ? '重试下载' : '立即更新';
      btn.disabled = false;
    } else {
      btn.textContent = '手动下载';
      btn.disabled = false;
    }
  }

  function resetUpdateTransient() {
    clearTimeout(state.updateTimer);
    state.updateTimer = null;
    state.updateStep = 'idle';
    state.updateFailed = false;
    if (state.updatePlan) state.updatePlan._progress = -1;
  }

  function openUpdateModal(info, plan) {
    if (!info || !info.has_update) return;
    state.updateInfo = info;
    state.updatePlan = Object.assign({
      auto_update: false,
      manual_url: info.html_url || '',
      manual_name: '',
      auto_reason: '',
    }, plan || {});
    resetUpdateTransient();
    const force = !!info.force_update;
    const manual = !!info.manual_update || !state.updatePlan.auto_update;
    $('update-title').textContent = `发现新版本 v${info.latest_version}`;
    $('update-pill').textContent = force ? '强制更新' : (manual ? '手动更新' : '更新');
    $('update-pill').classList.toggle('force', force);
    $('update-pill').classList.toggle('manual', !force && manual);
    $('update-modal').classList.toggle('force', force);
    $('update-close').classList.toggle('hidden', force);
    $('update-cancel-btn').classList.toggle('hidden', force);
    const notes = stripUpdateMarkers(info.notes);
    let body = '<p>当前版本：<strong>v' + escHTML(info.current_version) + '</strong> → 最新版本：<strong>v' + escHTML(info.latest_version) + '</strong></p>';
    if (force) body += '<blockquote><strong>强制更新：</strong>当前版本已停止支持，必须更新后才能继续使用，无法取消。</blockquote>';
    if (manual) {
      const reason = info.manual_update
        ? '该版本标记为手动更新'
        : (state.updatePlan.auto_reason || '当前环境无法自动替换文件');
      body += '<blockquote><strong>手动更新：</strong>' + escHTML(reason) + '，将打开镜像下载直链，请手动下载并安装/替换文件。</blockquote>';
    } else if (state.updatePlan.manual_name) {
      body += '<p>自动更新包：<code>' + escHTML(state.updatePlan.manual_name) + '</code>，下载后将校验 SHA-256 并在重启时替换文件。</p>';
    }
    if (info.html_url) {
      const href = safeUpdateHref(info.html_url);
      if (href) body += '<p><a href="' + escHTML(href) + '" target="_blank" rel="noopener noreferrer">打开发布页</a></p>';
    }
    body += notes ? renderMarkdown(notes) : '<p>本次更新没有附加说明。</p>';
    $('update-body').innerHTML = body;
    $('update-body').scrollTop = 0;
    setUpdateStatus('', false);
    setUpdateProgress(0, false);
    refreshUpdateButton();
    $('update-modal').classList.remove('hidden');
    if (state.updatePlan.auto_update) resumeUpdateStatus();
  }

  function closeUpdateModal() {
    if (updateIsForce()) return;
    clearTimeout(state.updateTimer);
    state.updateTimer = null;
    $('update-modal').classList.add('hidden');
  }

  function updateStopPolling() {
    clearTimeout(state.updateTimer);
    state.updateTimer = null;
  }

  function scheduleUpdatePoll() {
    updateStopPolling();
    state.updateTimer = setTimeout(pollUpdateStatus, 400);
  }

  function applyUpdateState(st) {
    if (!st) return;
    if (st.running) {
      state.updateStep = 'downloading';
      state.updateFailed = false;
      if (state.updatePlan) state.updatePlan._progress = typeof st.progress === 'number' ? st.progress : -1;
      setUpdateProgress(typeof st.progress === 'number' ? st.progress : -1, true);
      setUpdateStatus(st.status || '正在下载更新包…', false);
      refreshUpdateButton();
      scheduleUpdatePoll();
      return;
    }
    if (st.ready) {
      updateStopPolling();
      state.updateStep = 'ready';
      state.updateFailed = false;
      if (state.updatePlan) state.updatePlan._progress = 100;
      setUpdateProgress(100, true);
      setUpdateStatus(st.status || '更新包已下载并校验完成，点击“重启并安装”', false);
      refreshUpdateButton();
      return;
    }
    if (st.error) {
      updateStopPolling();
      state.updateStep = 'idle';
      state.updateFailed = true;
      if (state.updatePlan) state.updatePlan._progress = -1;
      setUpdateProgress(0, false);
      setUpdateStatus('自动更新失败：' + st.error, true);
      refreshUpdateButton();
    }
  }

  async function pollUpdateStatus() {
    if (state.updateStep !== 'downloading') return;
    try {
      const res = await api('/api/update/status');
      applyUpdateState(res.state || {});
    } catch (_) {
      if (state.updateStep === 'downloading') scheduleUpdatePoll();
    }
  }

  async function resumeUpdateStatus() {
    if (!updateIsAuto() || !state.updateInfo) return;
    try {
      const res = await api('/api/update/status');
      const st = res.state || {};
      if (st.running) {
        applyUpdateState(st);
      } else if (st.ready && st.version === state.updateInfo.latest_version) {
        applyUpdateState(st);
      }
    } catch (_) { /* status endpoint unavailable; keep idle */ }
  }

  async function startUpdateDownload() {
    if (state.updateStep === 'downloading' || state.updateStep === 'applying') return;
    state.updateStep = 'downloading';
    state.updateFailed = false;
    if (state.updatePlan) state.updatePlan._progress = -1;
    setUpdateProgress(-1, true);
    setUpdateStatus('正在准备下载更新包…', false);
    refreshUpdateButton();
    try {
      const res = await api('/api/update/download', { method: 'POST' });
      if (res && res.state) applyUpdateState(res.state);
      else scheduleUpdatePoll();
    } catch (e) {
      const data = e.data || {};
      if (data.manual_required) {
        state.updatePlan = Object.assign({}, state.updatePlan, {
          auto_update: false,
          manual_url: data.manual_url || (state.updatePlan && state.updatePlan.manual_url) || '',
          manual_name: data.manual_name || '',
          auto_reason: data.error || '当前环境无法自动替换文件',
        });
        state.updateStep = 'idle';
        state.updateFailed = false;
        const force = updateIsForce();
        $('update-pill').textContent = force ? '强制更新' : '手动更新';
        $('update-pill').classList.toggle('manual', !force);
        setUpdateProgress(0, false);
        setUpdateStatus('无法自动更新：' + (data.error || '当前环境不支持') + '。请点击“手动下载”打开镜像直链。', false);
        refreshUpdateButton();
        return;
      }
      state.updateStep = 'idle';
      state.updateFailed = true;
      setUpdateProgress(0, false);
      setUpdateStatus('下载更新失败：' + (e.message || '请检查网络后重试'), true);
      refreshUpdateButton();
    }
  }

  async function applyUpdateAndRestart() {
    if (state.updateStep !== 'ready') return;
    state.updateStep = 'applying';
    updateStopPolling();
    refreshUpdateButton();
    setUpdateStatus('正在重启并替换文件，程序会自动重新打开…', false);
    try {
      await api('/api/update/apply', { method: 'POST' });
      setUpdateStatus('已安排替换文件，程序即将退出并自动重启…', false);
      document.querySelectorAll('#update-modal button').forEach((el) => { el.disabled = true; });
    } catch (e) {
      state.updateStep = 'ready';
      refreshUpdateButton();
      setUpdateStatus('替换文件失败：' + (e.message || '请稍后重试'), true);
    }
  }

  function openManualUpdate() {
    const info = state.updateInfo;
    const plan = state.updatePlan || {};
    const url = safeUpdateHref(plan.manual_url) || safeUpdateHref(info && info.html_url);
    if (!url) {
      toast('手动更新链接为空，请稍后重试', true);
      return;
    }
    window.open(url, '_blank', 'noopener,noreferrer');
    if (!updateIsForce()) $('update-modal').classList.add('hidden');
  }

  function goToUpdateAction() {
    const info = state.updateInfo;
    if (!info) return;
    if (state.updateStep === 'ready') { applyUpdateAndRestart(); return; }
    if (state.updateStep === 'downloading' || state.updateStep === 'applying') return;
    if (updateIsAuto()) { startUpdateDownload(); return; }
    openManualUpdate();
  }

  async function checkAnnouncement() {
    try {
      const res = await api('/api/announcement');
      if (!res || !res.ok || !res.content || !res.sha256) return;
      if (res.dismissed_sha256 && res.dismissed_sha256 === res.sha256) return;
      state.announcementSha = res.sha256;
      $('announcement-body').innerHTML = renderMarkdown(res.content);
      $('announcement-body').scrollTop = 0;
      $('announcement-modal').classList.remove('hidden');
    } catch (_) { /* 公告获取失败不影响启动 */ }
  }

  function closeAnnouncementModal() {
    $('announcement-modal').classList.add('hidden');
  }

  async function dismissAnnouncementUntilNew() {
    const sha = state.announcementSha;
    if (!sha) { closeAnnouncementModal(); return; }
    const btn = $('announcement-dismiss-btn');
    btn.disabled = true;
    try {
      await api('/api/announcement/dismiss', { method: 'POST', body: { sha256: sha } });
      closeAnnouncementModal();
      toast('有新公告前不再提示');
    } catch (e) {
      toast('保存公告偏好失败：' + (e.message || '请稍后重试'), true);
    } finally {
      btn.disabled = false;
    }
  }

  /* ---------- settings ---------- */


  const SETTINGS_SCHEMA = [
    {
      id: 'general', title: '常规', desc: '主题、窗口行为、完成动作与通知。开关即时保存。',
      fields: [
        { path: 'general.theme', label: '主题', type: 'select', options: [['light', '浅色'], ['dark', '深色'], ['system', '跟随系统']], desc: '界面配色；跟随系统会随 Windows 显示模式自动切换。' },
        { path: 'general.start_maximized', label: '启动时最大化', type: 'bool', desc: 'Windows 桌面版下次启动生效；关闭后使用正常窗口大小。' },
        { path: 'general.minimize_to_tray', label: '最小化到托盘', type: 'bool', desc: 'Windows 桌面版关闭窗口时隐藏到系统托盘（托盘菜单可显示或退出），下载继续进行。' },
        { path: 'general.single_instance', label: '单实例', type: 'bool', desc: '只允许运行一个桌面版实例，再次打开会提示已运行（下次启动生效）。' },
        { path: 'general.completion_notify', label: '完成后通知', type: 'bool', desc: '任务完成或失败时弹出桌面通知和页内提示。' },
        { path: 'general.completion_open_dir', label: '完成后打开目录', type: 'bool', desc: '下载成功后自动打开输出目录。' },
        { path: 'general.autostart', label: '开机自启', type: 'bool', desc: '写入当前用户 Windows 启动项（仅桌面版）。' },
        { path: 'general.clipboard_watch', label: '剪贴板监听', type: 'bool', desc: '开启后定时读取系统剪贴板，识别到 B 站链接或分享文案时在输入区提示，可一键填入；可随时关闭。' },
        { path: 'general.webhook_url', label: '完成 Webhook', type: 'text', placeholder: 'https://example.com/webhook（留空关闭）', desc: '任务完成或失败时 POST JSON：含每个条目的标题、分P、UP主、输出路径、状态；直播录制完成也会发送（含房间号、主播、录制时长）。' },
      ],
    },
    {
      id: 'download', title: '下载', desc: '新任务默认的下载参数；下载卡片里可单次修改，显式命令行参数优先。',
      fields: [
        { path: 'download.quality', label: '默认画质', type: 'select', options: [['best', 'best · 自动最高'], ['8k', '8K'], ['dolby', '杜比视界'], ['hdr', 'HDR 真彩'], ['sdr', 'SDR 增强'], ['4k', '4K'], ['1080p60', '1080P 60帧'], ['1080p+', '1080P 高码率'], ['1080p', '1080P'], ['720p60', '720P 60帧'], ['720p', '720P'], ['480p', '480P'], ['360p', '360P'], ['240p', '240P']], desc: 'best 自动选择该视频最高可用画质。' },
        { path: 'download.codec', label: '编码偏好', type: 'select', options: [['auto', 'auto · 优先 AVC'], ['avc', 'AVC / H.264'], ['hevc', 'HEVC / H.265'], ['av1', 'AV1']], desc: 'HEVC / AV1 与 AVC 一样都是常用编码，可按设备兼容性或体积偏好选择。' },
        { path: 'download.audio', label: '音轨偏好', type: 'select', options: [['auto', 'auto · 自动最高码率'], ['192k', '192K'], ['132k', '132K'], ['64k', '64K'], ['dolby', '杜比全景声'], ['hires', 'Hi-Res 无损'], ['none', 'none · 不要音频']], desc: '默认选择最高码率的普通音轨。' },
        { path: 'download.audio_only', label: '默认仅音频', type: 'bool', desc: '新任务默认不下载视频，只提取音频。' },
        { path: 'download.all_pages', label: '默认全部 P / 全集', type: 'bool', desc: '新任务默认选中全部分 P / 剧集 / UP 主与收藏夹条目。' },
        { path: 'download.container', label: '视频容器', type: 'select', options: [['mp4', 'mp4'], ['mkv', 'mkv']], desc: '默认输出 mp4；mkv 更适合多条字幕/音轨。' },
        { path: 'download.audio_format', label: '仅音频格式', type: 'select', options: [['', '自动（普通 m4a / Hi-Res flac）'], ['m4a', 'm4a'], ['flac', 'flac'], ['mp3', 'mp3'], ['aac', 'aac'], ['wav', 'wav']], desc: '仅音频模式使用的输出格式。' },
        { path: 'download.jobs', label: '并发数', type: 'number', min: 1, max: 8, desc: '同时处理的任务数（1–8）。' },
        { path: 'download.retries', label: '失败重试', type: 'number', min: 0, max: 10, desc: '单个文件失败后的重试次数（0–10）。' },
        { path: 'download.timeout_sec', label: '请求超时（秒）', type: 'number', min: 5, max: 300, desc: '单次 API 请求超时时间。' },
        { path: 'download.segments', label: '单文件分片数', type: 'number', min: 1, max: 16, desc: '1=关闭；2–16 对支持 Range 的大文件使用并行分片下载。' },
        { path: 'download.speed_limit_kb', label: '限速（KB/s）', type: 'number', min: 0, max: 1048576, desc: '每个文件的下载限速；0=不限速。' },
        { path: 'download.disk_warn_gb', label: '磁盘不足提醒（GB）', type: 'number', min: 0, max: 10240, desc: '目标磁盘剩余空间低于该值时提醒；0=关闭。' },
        { path: 'download.auto_quality_fallback', label: '自动清晰度回退', type: 'bool', desc: '请求的清晰度不可用时自动选最接近的较低清晰度；关闭后直接报错。' },
        { path: 'download.stop_on_error', label: '批量遇错停止', type: 'bool', desc: '批量任务遇到第一个失败后停止后续条目；默认继续并汇总失败。' },
      ],
    },
    {
      id: 'naming', title: '保存与命名', desc: '按 UP 主共用同一个文件夹，不按视频再建子文件夹；分 P 用标题/BV号 + P 序号区分。',
      fields: [
        { path: 'naming.default_dir', label: '默认输出目录', type: 'text', placeholder: '留空 = 可执行文件同目录/downloads', desc: '新任务的默认输出目录；支持绝对路径或相对可执行文件的路径。' },
        { path: 'naming.folder_mode', label: '文件夹模式', type: 'select', options: [['uploader', '按 UP 主共用文件夹（推荐）'], ['source', '按合集 / 收藏夹 / 来源标题']], desc: '按 UP 主：同一 UP 主的所有视频（包括单个视频）都放进同一个 UP 主文件夹，不按视频再建子文件夹；字幕/封面/弹幕/元数据等附加文件与视频放在同一 UP 主文件夹内。无 UP 主信息时按合集 / 收藏夹 / 来源标题分组。' },
        { path: 'naming.template', label: '命名模板', type: 'template', placeholder: '如 {up}/{date}/{title} [{bv}]-P{p}（留空使用内置命名）', desc: '可用变量：{title} {part} {p} {label} {bv} {up} {date} {quality} {type} {cid} {aid} {ep} {season}；用 / 分隔子目录。' },
        { path: 'naming.conflict', label: '同名冲突处理', type: 'select', options: [['skip', '跳过'], ['rename', '自动重命名（加 (1)）'], ['overwrite', '覆盖']], desc: '输出文件已存在时的处理策略。' },
        { path: 'naming.dedupe', label: '已下载去重', type: 'bool', desc: '记录已完成视频；下次遇到同一视频且文件仍存在时自动跳过。' },
        { path: 'naming.temp_dir', label: '临时目录', type: 'text', placeholder: '留空 = 输出目录/.bilidl-tmp', desc: '下载中的 .part / 分片 / 混流临时文件位置，成功后自动清理。' },
      ],
    },
    {
      id: 'extras', title: '字幕与附加', desc: '新任务默认的附带文件与弹幕格式。',
      fields: [
        { path: 'extras.subtitle', label: '下载字幕', type: 'bool', desc: '保存匹配字幕为 SRT。' },
        { path: 'extras.sub_lang', label: '字幕语言', type: 'text', placeholder: '留空 = 默认中文优先，如 zh-CN / en-US / all', desc: '勾选下载或内嵌字幕时生效。' },
        { path: 'extras.embed_subtitle', label: '内嵌字幕', type: 'bool', desc: '将首选字幕内嵌到视频并同时保存 SRT。' },
        { path: 'extras.cover', label: '下载封面', type: 'bool', desc: '保存视频/直播封面到视频同目录。' },
        { path: 'extras.danmaku', label: '下载弹幕', type: 'bool', desc: '普通视频 / 番剧 / 课程可用。' },
        { path: 'extras.danmaku_format', label: '弹幕格式', type: 'select', options: [['xml', 'xml'], ['ass', 'ass · 字幕样式']], desc: 'ass 会转换为带颜色和滚动效果的 ASS 字幕。' },
        { path: 'extras.save_info', label: '保存元数据', type: 'bool', desc: '保存视频信息与所选流信息 JSON。' },
      ],
    },
    {
      id: 'network', title: '网络与账号', desc: '代理、UA、请求节奏、重试退避与账号池策略。',
      fields: [
        { path: 'network.proxy', label: '代理', type: 'text', placeholder: 'http://127.0.0.1:7890 或 socks5://127.0.0.1:1080', desc: '留空使用系统代理环境；命令行 --proxy 优先。' },
        { path: 'network.user_agent', label: 'User-Agent', type: 'text', placeholder: '留空使用内置桌面 Chrome UA', desc: '自定义 API 请求 UA。' },
        { path: 'network.request_interval_min_ms', label: '请求间隔下限（ms）', type: 'number', min: 0, max: 60000, desc: '每次 API 请求之间的随机间隔下限；0=不等待。' },
        { path: 'network.request_interval_max_ms', label: '请求间隔上限（ms）', type: 'number', min: 0, max: 60000, desc: '随机间隔上限（不能小于下限）。' },
        { path: 'network.retry_backoff', label: '重试退避方式', type: 'select', options: [['exponential', '指数退避（1s、2s、4s…）'], ['fixed', '固定 1 秒']], desc: '下载失败重试时的等待策略，上限由下一项控制。' },
        { path: 'network.retry_max_wait_sec', label: '重试最长等待（秒）', type: 'number', min: 1, max: 120, desc: '单次重试等待上限。' },
        { path: 'network.connect_timeout_sec', label: '连接超时（秒）', type: 'number', min: 3, max: 120, desc: 'TLS 握手 / 建立连接超时。' },
        { path: 'network.read_timeout_sec', label: '响应超时（秒）', type: 'number', min: 5, max: 600, desc: '等待 API 响应头的超时。' },
        { path: 'accounts.rotation', label: '账号轮换策略', type: 'select', options: [['round_robin', '按顺序轮询（默认）'], ['priority', '优先第一个可用账号'], ['least_used', '最少使用优先']], desc: '账号池遇到风控 / 失效时的切换方式。' },
        { path: 'accounts.auto_switch_412', label: '遇 412 自动切换账号', type: 'bool', desc: '遇到 HTTP 412 / 风控码 -412 时自动切换到下一个账号；关闭后直接报错。' },
        { path: 'accounts.auto_refresh_cookie', label: 'Cookie 自动续期', type: 'bool', desc: '登录失效时尝试用已保存的 Refresh Token 自动续期后再继续任务。' },
        { path: 'accounts.health_check_on_start', label: '启动时账号健康检查', type: 'bool', desc: '桌面版启动后检测登录状态并提示结果。' },
      ],
    },
    {
      id: 'live', title: '直播', desc: '直播录制等待、分段与临时格式。',
      fields: [
        { path: 'live.wait_live', label: '未开播时等待并自动录制', type: 'bool', desc: '直播未开播时持续检查，检测到开播后自动开始录制。' },
        { path: 'live.poll_interval_sec', label: '开播轮询间隔（秒）', type: 'number', min: 3, max: 300, desc: '等待开播时每隔多久检查一次（3–300）。' },
        { path: 'live.segment_minutes', label: '录制分段（分钟）', type: 'number', min: 0, max: 1440, desc: '0=单个文件；大于 0 时每 N 分钟切一段，结束后逐段转封装。' },
        { path: 'live.format', label: '临时录制格式', type: 'select', options: [['ts', 'ts'], ['flv', 'flv']], desc: '录制时的临时封装，结束后自动转封装为最终 mp4。' },
      ],
    },
    {
      id: 'advanced', title: '高级与诊断', desc: 'ffmpeg 路径、日志、诊断导出与恢复默认。',
      fields: [
        { path: 'advanced.ffmpeg', label: 'ffmpeg 路径', type: 'text', placeholder: '留空从 PATH 查找 ffmpeg', desc: '可填写 ffmpeg 可执行文件完整路径；命令行 --ffmpeg 优先。' },
        { path: 'advanced.log_level', label: '日志级别', type: 'select', options: [['debug', 'debug'], ['info', 'info'], ['warn', 'warn'], ['error', 'error']], desc: '控制下载/直播任务日志：debug 含调试信息，info 默认，warn 仅警告与错误，error 仅错误；进度条与下载结果不受影响。' },
        { path: 'advanced.log_retention_days', label: '日志保留天数', type: 'number', min: 1, max: 365, desc: '桌面版 logs/ 目录中任务日志的保留天数，启动时清理过期日志。' },
        { path: 'advanced.reset_all', label: '恢复全部默认值', type: 'action', desc: '把所有设置（含常规、下载、命名、附加、网络、账号、直播、高级）恢复为内置默认值，下载预设会保留。' },
      ],
    },
    { id: 'about', title: '更新与关于', desc: '检查新版本并校验下载文件的 SHA-256。', fields: [] },
    { id: 'presets', title: '下载预设', desc: '把当前「下载 / 保存与命名 / 字幕与附加」三组设置保存为命名预设，随时一键套用。', fields: [] },
  ];

  const TASK_FIELD_KEYS = ['quality', 'codec', 'audio', 'audio_only', 'all', 'include_extras', 'output', 'subtitle', 'sub_lang', 'embed_subtitle', 'cover', 'danmaku', 'save_info', 'jobs', 'retries', 'overwrite', 'live_format', 'wait_live', 'container', 'audio_format', 'danmaku_format'];

  function cloneJSON(v) { return JSON.parse(JSON.stringify(v)); }

  function getPath(obj, path) {
    return path.split('.').reduce((acc, k) => (acc == null ? undefined : acc[k]), obj);
  }

  function setPath(obj, path, value) {
    const keys = path.split('.');
    let cur = obj;
    for (let i = 0; i < keys.length - 1; i++) {
      if (cur[keys[i]] == null || typeof cur[keys[i]] !== 'object') cur[keys[i]] = {};
      cur = cur[keys[i]];
    }
    cur[keys[keys.length - 1]] = value;
  }

  function defaultOutputFromSettings(st) {
    const dir = String((st && st.naming && st.naming.default_dir) || '').trim();
    if (!dir) return (state.boot && state.boot.default_output) || 'downloads';
    if (/^(?:[A-Za-z]:[\\/]|\/)/.test(dir)) return dir;
    const base = (state.boot && state.boot.cli_dir) || '';
    if (!base) return dir;
    const sep = base.includes('\\') && !base.includes('/') ? '\\' : '/';
    return base.replace(/[\\/]+$/, '') + sep + dir.replace(/^[\\/]+/, '');
  }

  function buildTaskDefaults(st) {
    const d = st.download, e = st.extras, n = st.naming, l = st.live;
    const subtitle = Boolean(e.subtitle);
    const embed = Boolean(e.embed_subtitle);
    return {
      quality: d.quality || 'best',
      codec: d.codec || 'auto',
      audio: d.audio || 'auto',
      audio_only: Boolean(d.audio_only),
      all: Boolean(d.all_pages),
      include_extras: false,
      output: defaultOutputFromSettings(st),
      subtitle,
      sub_lang: (subtitle || embed) ? (e.sub_lang || '') : '',
      embed_subtitle: embed,
      cover: Boolean(e.cover),
      danmaku: Boolean(e.danmaku),
      save_info: Boolean(e.save_info),
      jobs: Number(d.jobs) || 1,
      retries: Number(d.retries) || 0,
      overwrite: n.conflict === 'overwrite',
      live_format: l.format || 'ts',
      wait_live: Boolean(l.wait_live),
      container: d.container || 'mp4',
      audio_format: d.audio_format || '',
      danmaku_format: e.danmaku_format || 'xml',
    };
  }

  function taskFieldsFromRequest(req) {
    const out = {};
    TASK_FIELD_KEYS.forEach((k) => { out[k] = req[k]; });
    return out;
  }

  function isTaskModified() {
    if (!state.taskDefaults) return false;
    const req = taskFieldsFromRequest(collectRequest());
    return TASK_FIELD_KEYS.some((k) => String(req[k]) !== String(state.taskDefaults[k]));
  }

  function updateTaskModified() {
    const badge = $('task-modified');
    const btn = $('task-reset-btn');
    if (!badge || !btn) return;
    const mod = isTaskModified();
    badge.classList.toggle('hidden', !mod);
    btn.classList.toggle('hidden', !mod);
  }

  function ensureSelectValue(sel, value, label) {
    if (!sel) return;
    const has = Array.from(sel.options).some((o) => o.value === value);
    if (!has) {
      const opt = document.createElement('option');
      opt.value = value;
      opt.textContent = label || value;
      sel.appendChild(opt);
    }
    sel.value = value;
  }

  function applySettingsDefaultsToForm(force) {
    if (!state.settings) return;
    const st = state.settings;
    const wasModified = force ? false : isTaskModified();
    if (force || !wasModified) {
      const d = st.download, e = st.extras, n = st.naming, l = st.live;
      const qualitySel = $('quality');
      ensureSelectValue(qualitySel, d.quality || 'best', (d.quality || 'best') + ' · 设置默认');
      ensureSelectValue($('codec'), d.codec || 'auto');
      ensureSelectValue($('audio'), d.audio || 'auto');
      $('video').checked = !d.audio_only;
      $('container').value = d.container || 'mp4';
      $('audio-format').value = d.audio_format || '';
      $('output').value = defaultOutputFromSettings(st);
      $('all').checked = Boolean(d.all_pages);
      $('subtitle').checked = Boolean(e.subtitle);
      $('embed-subtitle').checked = Boolean(e.embed_subtitle);
      $('cover').checked = Boolean(e.cover);
      $('danmaku').checked = Boolean(e.danmaku);
      $('danmaku-format').value = e.danmaku_format || 'xml';
      $('save-info').checked = Boolean(e.save_info);
      $('sub-lang').value = e.sub_lang || '';
      ensureSelectValue($('jobs'), String(d.jobs || 1), String(d.jobs || 1));
      ensureSelectValue($('retries'), String(d.retries || 0), String(d.retries || 0));
      $('overwrite').checked = n.conflict === 'overwrite';
      $('live-format').value = l.format || 'ts';
      $('wait-live').checked = Boolean(l.wait_live);
    }
    state.taskDefaults = buildTaskDefaults(st);
    updateTaskModified();
    if (force) {
      syncControls();
      syncEpisodeSelection();
      updatePreview();
    }
  }

  function effectiveThemeName() {
    let pref = 'light';
    if (state.settings && state.settings.general && state.settings.general.theme) {
      pref = state.settings.general.theme;
    } else {
      try { pref = localStorage.getItem('bilidl-theme') || 'light'; } catch (_) { /* ignore */ }
    }
    if (pref === 'system') {
      return (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) ? 'dark' : 'light';
    }
    return pref === 'dark' ? 'dark' : 'light';
  }

  function applyThemePreference() {
    const eff = effectiveThemeName();
    document.documentElement.dataset.theme = eff;
    try { localStorage.setItem('bilidl-theme', eff); } catch (_) { /* ignore */ }
  }

  function templatePreviewText(tpl) {
    const raw = String(tpl || '').trim();
    if (!raw) return '留空：使用内置默认命名（遵循「文件夹模式」规则，例如 输出目录/UP主名/视频标题.mp4）';
    const sample = raw
      .replace(/\{up\}/g, '某UP主').replace(/\{owner\}/g, '某UP主')
      .replace(/\{date\}/g, '20261223').replace(/\{title\}/g, '视频标题')
      .replace(/\{bv\}/g, 'BV1GJ411x7h7').replace(/\{bvid\}/g, 'BV1GJ411x7h7')
      .replace(/\{p\}/g, '1').replace(/\{part\}/g, '分P标题').replace(/\{label\}/g, 'P1')
      .replace(/\{quality\}/g, '1080p').replace(/\{type\}/g, 'video')
      .replace(/\{cid\}/g, '123456789').replace(/\{aid\}/g, '12345678')
      .replace(/\{ep\}/g, '1').replace(/\{season\}/g, '1');
    const base = defaultOutputFromSettings(state.settings || {});
    return '预览：' + base.replace(/[\\/]+$/, '') + '/' + sample + '.mp4';
  }

  function renderSettingsTabs() {
    const wrap = $('settings-tabs');
    if (!wrap) return;
    wrap.textContent = '';
    SETTINGS_SCHEMA.forEach((sec) => {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'settings-tab' + (sec.id === state.settingsSection ? ' active' : '');
      btn.textContent = sec.title;
      btn.setAttribute('role', 'tab');
      btn.setAttribute('aria-selected', sec.id === state.settingsSection ? 'true' : 'false');
      btn.addEventListener('click', () => {
        state.settingsSection = sec.id;
        renderSettingsTabs();
        renderSettingsBody();
      });
      wrap.appendChild(btn);
    });
  }

  async function persistSettingsDraft(draft, opts = {}) {
    try {
      const res = await api('/api/settings', { method: 'POST', body: { settings: draft } });
      state.settings = res.settings;
      if (res.warnings && res.warnings.length) toast(res.warnings.join('；'), true);
      applyThemePreference();
      syncClipboardWatch();
      const wasModified = isTaskModified();
      if (opts.forceForm) {
        applySettingsDefaultsToForm(true);
      } else if (!wasModified) {
        applySettingsDefaultsToForm(false);
      } else {
        state.taskDefaults = buildTaskDefaults(state.settings);
        updateTaskModified();
      }
      if (opts.rerender) renderSettingsBody();
      if (opts.toast) toast(opts.toast);
      return true;
    } catch (e) {
      toast('保存设置失败：' + (e.message || '未知错误'), true);
      if (opts.rerender !== false) renderSettingsBody();
      return false;
    }
  }

  async function resetSettingsFields(paths, opts = {}) {
    const draft = cloneJSON(state.settings);
    paths.forEach((path) => {
      const dv = getPath(state.settingsDefaults, path);
      if (dv !== undefined) setPath(draft, path, cloneJSON(dv));
    });
    draft.presets = draft.presets || [];
    return persistSettingsDraft(draft, Object.assign({ rerender: true, toast: '已恢复默认值' }, opts));
  }

  function updateRowModified(row, path) {
    const mod = String(getPath(state.settings, path)) !== String(getPath(state.settingsDefaults, path));
    row.classList.toggle('modified', mod);
    const btn = row.querySelector('.setting-reset');
    if (btn) btn.disabled = !mod;
  }

  function buildSettingRow(field) {
    const row = document.createElement('div');
    row.className = 'setting-item';
    row.dataset.path = field.path;
    const val = getPath(state.settings, field.path);
    const def = getPath(state.settingsDefaults, field.path);
    const isMod = String(val) !== String(def);
    if (isMod) row.classList.add('modified');

    const labelWrap = document.createElement('div');
    const label = document.createElement('div');
    label.className = 'setting-label';
    label.textContent = field.label;
    labelWrap.appendChild(label);
    if (field.desc) {
      const desc = document.createElement('div');
      desc.className = 'setting-desc';
      desc.textContent = field.desc;
      labelWrap.appendChild(desc);
    }

    const ctl = document.createElement('div');
    ctl.className = 'setting-control';
    let controlEl = null;
    if (field.type === 'bool') {
      const sw = document.createElement('label');
      sw.className = 'toggle';
      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = Boolean(val);
      cb.setAttribute('aria-label', field.label);
      const slider = document.createElement('span');
      sw.append(cb, slider);
      cb.addEventListener('change', async () => {
        const draft = cloneJSON(state.settings);
        setPath(draft, field.path, cb.checked);
        if (field.path === 'general.completion_notify' && cb.checked && window.Notification && Notification.permission === 'default') {
          try { await Notification.requestPermission(); } catch (_) { /* ignore */ }
        }
        const ok = await persistSettingsDraft(draft, { toast: field.label + (cb.checked ? '：已开启' : '：已关闭') });
        if (!ok) { cb.checked = !cb.checked; }
        updateRowModified(row, field.path);
      });
      ctl.appendChild(sw);
      controlEl = cb;
    } else if (field.type === 'select') {
      const sel = document.createElement('select');
      sel.setAttribute('aria-label', field.label);
      (field.options || []).forEach(([v, text]) => {
        const opt = document.createElement('option');
        opt.value = v;
        opt.textContent = text;
        sel.appendChild(opt);
      });
      sel.value = val == null ? '' : String(val);
      sel.addEventListener('change', async () => {
        const draft = cloneJSON(state.settings);
        setPath(draft, field.path, sel.value);
        const ok = await persistSettingsDraft(draft, { toast: field.label + '已保存' });
        if (!ok) { sel.value = String(getPath(state.settings, field.path)); }
        updateRowModified(row, field.path);
      });
      ctl.appendChild(sel);
      controlEl = sel;
    } else if (field.type === 'template') {
      const input = document.createElement('input');
      input.type = 'text';
      input.spellcheck = false;
      input.value = val == null ? '' : String(val);
      input.placeholder = field.placeholder || '';
      input.setAttribute('aria-label', field.label);
      ctl.appendChild(input);
      controlEl = input;
      const preview = document.createElement('div');
      preview.className = 'template-preview';
      preview.textContent = templatePreviewText(input.value);
      row.appendChild(labelWrap);
      row.appendChild(ctl);
      input.addEventListener('input', () => { preview.textContent = templatePreviewText(input.value); });
      input.addEventListener('change', async () => {
        const draft = cloneJSON(state.settings);
        setPath(draft, field.path, input.value.trim());
        const ok = await persistSettingsDraft(draft, { toast: field.label + '已保存' });
        if (!ok) { input.value = getPath(state.settings, field.path) || ''; }
        preview.textContent = templatePreviewText(getPath(state.settings, field.path) || '');
        updateRowModified(row, field.path);
      });
      const resetBtn = document.createElement('button');
      resetBtn.type = 'button';
      resetBtn.className = 'setting-reset';
      resetBtn.textContent = '恢复默认';
      resetBtn.disabled = String(val) === String(def);
      resetBtn.addEventListener('click', () => resetSettingsFields([field.path]));
      row.appendChild(resetBtn);
      row.appendChild(preview);
      const help = document.createElement('div');
      help.className = 'template-help';
      help.innerHTML = '变量：<code>{title}</code> 标题 <code>{part}</code> 分P标题 <code>{p}</code> P序号 <code>{label}</code> 标签 <code>{bv}</code> BV号 <code>{up}</code> UP主 <code>{date}</code> 发布日期 <code>{quality}</code> 画质 <code>{type}</code> 类型 <code>{cid}</code> <code>{aid}</code> <code>{ep}</code> <code>{season}</code>；<code>/</code> 分隔子目录（输出目录为根）。';
      row.appendChild(help);
      return row;
    } else if (field.type === 'action') {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'btn btn-small btn-ghost-danger';
      btn.textContent = '恢复全部默认';
      btn.addEventListener('click', () => resetAllSettings());
      ctl.appendChild(btn);
      row.appendChild(labelWrap);
      row.appendChild(ctl);
      row.appendChild(document.createElement('span'));
      return row;
    } else {
      const input = document.createElement('input');
      input.type = field.type === 'number' ? 'number' : 'text';
      if (field.type === 'number') {
        if (field.min !== undefined) input.min = String(field.min);
        if (field.max !== undefined) input.max = String(field.max);
        input.step = '1';
      }
      input.spellcheck = false;
      input.value = val == null ? '' : String(val);
      input.placeholder = field.placeholder || '';
      input.setAttribute('aria-label', field.label);
      input.addEventListener('change', async () => {
        let next = input.value;
        if (field.type === 'number') {
          const n = parseInt(String(next).trim(), 10);
          if (!Number.isFinite(n)) { toast(field.label + ' 需要整数', true); input.value = getPath(state.settings, field.path); return; }
          if ((field.min !== undefined && n < field.min) || (field.max !== undefined && n > field.max)) {
            toast(`${field.label} 需在 ${field.min}–${field.max} 之间`, true);
            input.value = getPath(state.settings, field.path);
            return;
          }
          next = n;
        } else {
          next = String(next).trim();
        }
        const draft = cloneJSON(state.settings);
        setPath(draft, field.path, next);
        const ok = await persistSettingsDraft(draft, { toast: field.label + '已保存' });
        if (!ok) { input.value = getPath(state.settings, field.path); }
        else { input.value = String(getPath(state.settings, field.path)); }
        updateRowModified(row, field.path);
      });
      ctl.appendChild(input);
      controlEl = input;
    }

    row.appendChild(labelWrap);
    row.appendChild(ctl);
    const resetBtn = document.createElement('button');
    resetBtn.type = 'button';
    resetBtn.className = 'setting-reset';
    resetBtn.textContent = '恢复默认';
    resetBtn.disabled = !isMod;
    resetBtn.addEventListener('click', () => resetSettingsFields([field.path]));
    row.appendChild(resetBtn);
    void controlEl;
    return row;
  }

  function renderPresetsBody(body) {
    const presets = Array.isArray(state.settings.presets) ? state.settings.presets : [];
    const head = document.createElement('div');
    head.className = 'settings-section-head';
    const desc = document.createElement('div');
    desc.className = 'settings-section-desc';
    desc.textContent = '预设会保存「下载 / 保存与命名 / 字幕与附加」三组的完整快照。应用预设会直接覆盖这三组设置。';
    head.appendChild(desc);
    body.appendChild(head);

    if (!presets.length) {
      const empty = document.createElement('div');
      empty.className = 'preset-empty';
      empty.textContent = '还没有下载预设。在下方输入名称并点击「保存当前设置为预设」，例如「收藏夹」「直播」「高画质收藏」。';
      body.appendChild(empty);
    } else {
      const row = document.createElement('div');
      row.className = 'preset-row';
      const sel = document.createElement('select');
      sel.id = 'preset-select';
      sel.setAttribute('aria-label', '选择下载预设');
      presets.forEach((p) => {
        const opt = document.createElement('option');
        opt.value = p.name;
        opt.textContent = p.name;
        sel.appendChild(opt);
      });
      const applyBtn = document.createElement('button');
      applyBtn.type = 'button';
      applyBtn.className = 'btn btn-small btn-primary-soft';
      applyBtn.textContent = '应用预设';
      applyBtn.addEventListener('click', async () => {
        const name = sel.value;
        const p = (state.settings.presets || []).find((x) => x.name === name);
        if (!p) return;
        const draft = cloneJSON(state.settings);
        draft.download = cloneJSON(p.download);
        draft.naming = cloneJSON(p.naming);
        draft.extras = cloneJSON(p.extras);
        await persistSettingsDraft(draft, { rerender: true, forceForm: true, toast: `已应用预设：${name}` });
      });
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'btn btn-small btn-ghost-danger';
      delBtn.textContent = '删除预设';
      delBtn.addEventListener('click', async () => {
        const name = sel.value;
        if (!name) return;
        const draft = cloneJSON(state.settings);
        draft.presets = (draft.presets || []).filter((x) => x.name !== name);
        await persistSettingsDraft(draft, { rerender: true, toast: `已删除预设：${name}` });
      });
      const summary = document.createElement('div');
      summary.className = 'template-preview';
      const describe = () => {
        const p = (state.settings.presets || []).find((x) => x.name === sel.value);
        if (!p) { summary.textContent = ''; return; }
        const d = p.download || {}, n = p.naming || {}, e = p.extras || {};
        summary.textContent = `画质 ${d.quality || 'best'} · 编码 ${d.codec || 'auto'} · 容器 ${d.container || 'mp4'} · 并发 ${d.jobs || 1} · 文件夹 ${n.folder_mode || 'uploader'} · 冲突 ${n.conflict || 'skip'} · 字幕 ${e.subtitle ? '开' : '关'} · 封面 ${e.cover ? '开' : '关'} · 弹幕 ${e.danmaku ? '开' : '关'}`;
      };
      sel.addEventListener('change', describe);
      row.append(sel, applyBtn, delBtn);
      body.appendChild(row);
      body.appendChild(summary);
      describe();
    }

    const saveRow = document.createElement('div');
    saveRow.className = 'preset-row';
    const nameInput = document.createElement('input');
    nameInput.type = 'text';
    nameInput.id = 'preset-name-input';
    nameInput.placeholder = '新预设名称，如 收藏夹 / 直播 / 高画质';
    nameInput.style.flex = '1';
    nameInput.style.minWidth = '200px';
    nameInput.style.padding = '6px 9px';
    nameInput.style.border = '1px solid var(--border)';
    nameInput.style.borderRadius = '8px';
    nameInput.style.background = 'var(--surface)';
    nameInput.style.color = 'var(--text)';
    const saveBtn = document.createElement('button');
    saveBtn.type = 'button';
    saveBtn.className = 'btn btn-small';
    saveBtn.textContent = '保存当前设置为预设';
    saveBtn.addEventListener('click', async () => {
      const name = nameInput.value.trim();
      if (!name) { toast('请输入预设名称', true); nameInput.focus(); return; }
      const draft = cloneJSON(state.settings);
      draft.presets = draft.presets || [];
      const snap = { name, download: cloneJSON(draft.download), naming: cloneJSON(draft.naming), extras: cloneJSON(draft.extras) };
      const idx = draft.presets.findIndex((x) => String(x.name).toLowerCase() === name.toLowerCase());
      if (idx >= 0) draft.presets[idx] = snap; else draft.presets.push(snap);
      await persistSettingsDraft(draft, { rerender: true, toast: `已保存预设：${name}` });
    });
    saveRow.append(nameInput, saveBtn);
    body.appendChild(saveRow);
  }

  function renderSettingsBody() {
    const body = $('settings-body');
    if (!body || !state.settings) return;
    body.textContent = '';
    const sec = SETTINGS_SCHEMA.find((x) => x.id === state.settingsSection) || SETTINGS_SCHEMA[0];
    if (sec.id === 'presets') { renderPresetsBody(body); return; }
    if (sec.id === 'about') { renderAboutBody(body); return; }
    const head = document.createElement('div');
    head.className = 'settings-section-head';
    const desc = document.createElement('div');
    desc.className = 'settings-section-desc';
    desc.textContent = sec.desc || '';
    const resetGroup = document.createElement('button');
    resetGroup.type = 'button';
    resetGroup.className = 'btn btn-small btn-ghost';
    resetGroup.textContent = '恢复本组默认值';
    resetGroup.addEventListener('click', () => {
      const draft = cloneJSON(state.settings);
      (state.settingsDefaults ? Object.keys(state.settingsDefaults) : []).forEach(() => {});
      const grp = sec.id;
      if (state.settingsDefaults && state.settingsDefaults[grp]) {
        draft[grp] = cloneJSON(state.settingsDefaults[grp]);
      }
      draft.presets = draft.presets || [];
      persistSettingsDraft(draft, { rerender: true, toast: `已恢复「${sec.title}」默认值` });
    });
    head.append(desc, resetGroup);
    body.appendChild(head);
    sec.fields.forEach((f) => body.appendChild(buildSettingRow(f)));
  }

  function renderAboutBody(body) {
    const wrap = document.createElement('div');
    wrap.className = 'settings-about';
    const desc = document.createElement('div');
    desc.className = 'settings-section-desc';
    const ver = (state.boot && state.boot.version) ? state.boot.version : '0.0.1';
    desc.textContent = '当前版本 v' + ver + '。检查更新会访问 GitHub Releases，并列出各平台下载地址与 SHA-256。';
    wrap.appendChild(desc);

    const bar = document.createElement('div');
    bar.style.cssText = 'display:flex;gap:8px;align-items:center;margin:12px 0;flex-wrap:wrap;';
    const checkBtn = document.createElement('button');
    checkBtn.type = 'button';
    checkBtn.className = 'btn btn-small btn-primary';
    checkBtn.textContent = '检查更新';
    const result = document.createElement('div');
    result.className = 'settings-section-desc';
    result.style.whiteSpace = 'pre-wrap';
    bar.appendChild(checkBtn);
    wrap.appendChild(bar);
    wrap.appendChild(result);

    const verifyBox = document.createElement('div');
    verifyBox.style.cssText = 'margin-top:14px;padding-top:12px;border-top:1px solid var(--line, #e5e7eb);';
    const vTitle = document.createElement('div');
    vTitle.textContent = 'SHA-256 校验';
    vTitle.style.fontWeight = '600';
    const vDesc = document.createElement('div');
    vDesc.className = 'settings-section-desc';
    vDesc.textContent = '选择下载到的发布文件，在浏览器本地计算 SHA-256；可填入上方显示的期望值进行比对，不会上传文件。';
    const expected = document.createElement('input');
    expected.type = 'text';
    expected.placeholder = '期望的 SHA-256（可留空，仅计算）';
    expected.className = 'setting-input';
    expected.style.cssText = 'width:100%;margin-top:8px;font-family:monospace;font-size:12px;';
    const file = document.createElement('input');
    file.type = 'file';
    file.style.cssText = 'margin-top:8px;';
    const vResult = document.createElement('div');
    vResult.style.cssText = 'white-space:pre-wrap;word-break:break-all;margin-top:8px;font-family:monospace;font-size:12px;';
    verifyBox.append(vTitle, vDesc, expected, file, vResult);
    wrap.appendChild(verifyBox);
    body.appendChild(wrap);

    file.addEventListener('change', async () => {
      const f = file.files && file.files[0];
      if (!f) { vResult.textContent = ''; return; }
      try {
        const buf = await f.arrayBuffer();
        const digest = await crypto.subtle.digest('SHA-256', buf);
        const hex = Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, '0')).join('');
        const exp = expected.value.trim().toLowerCase().replace(/^sha256:/, '');
        vResult.textContent = '文件: ' + f.name + '\n实际 SHA-256: ' + hex + (exp ? ('\n' + (exp === hex ? '✅ 校验通过：文件完整' : '❌ 校验失败：与期望值不一致，请重新下载')) : '');
      } catch (e) { vResult.textContent = '计算失败：' + (e.message || e); }
    });

    checkBtn.addEventListener('click', async () => {
      checkBtn.disabled = true;
      result.textContent = '正在检查更新…';
      try {
        const res = await api('/api/update/check', { method: 'POST' });
        const info = res.info || {};
        result.textContent = '';
        const head = document.createElement('div');
        head.style.fontWeight = '600';
        head.textContent = info.has_update
          ? ('发现新版本 v' + info.latest_version + '（当前 v' + info.current_version + '）')
          : ('当前 v' + info.current_version + ' 已是最新版本（最新 v' + info.latest_version + '）');
        result.appendChild(head);
        const cleanNotes = stripUpdateMarkers(info.notes);
        if (cleanNotes) {
          const notes = document.createElement('div');
          notes.style.cssText = 'margin-top:6px;white-space:pre-wrap;';
          notes.textContent = cleanNotes;
          result.appendChild(notes);
        }
        const releaseHref = safeUpdateHref(info.html_url);
        if (releaseHref) {
          const link = document.createElement('a');
          link.href = releaseHref; link.target = '_blank'; link.rel = 'noopener'; link.textContent = '打开发布页';
          link.style.cssText = 'display:inline-block;margin-top:8px;color:#d63384;';
          result.appendChild(link);
        }
        const assets = info.assets || [];
        if (assets.length) {
          const list = document.createElement('div');
          list.style.cssText = 'margin-top:10px;display:flex;flex-direction:column;gap:8px;';
          assets.forEach((a) => {
            const row = document.createElement('div');
            row.style.cssText = 'padding:8px;border:1px solid var(--line, #e5e7eb);border-radius:8px;';
            const nm = document.createElement('div');
            nm.style.fontWeight = '600';
            nm.textContent = a.name + (a.size ? (' · ' + (a.size / 1048576).toFixed(1) + ' MB') : '');
            const sha = document.createElement('div');
            sha.style.cssText = 'font-family:monospace;font-size:11px;word-break:break-all;margin-top:3px;';
            sha.textContent = a.sha256 ? ('SHA-256: ' + a.sha256) : 'SHA-256: 发布包未提供摘要';
            row.append(nm, sha);
            if (a.sha256) {
              const use = document.createElement('button');
              use.type = 'button'; use.className = 'btn btn-small'; use.textContent = '校验本地文件时使用此摘要';
              use.style.marginTop = '6px';
              use.addEventListener('click', () => { expected.value = a.sha256; expected.scrollIntoView({ block: 'center' }); file.focus(); });
              row.appendChild(use);
            }
            list.appendChild(row);
          });
          result.appendChild(list);
        }
        if (info.has_update) openUpdateModal(info, res);
      } catch (e) {
        result.textContent = '检查更新失败：' + (e.message || '请检查网络连接');
      } finally { checkBtn.disabled = false; }
    });
  }

  async function openSettingsModal() {
    $('settings-modal').classList.remove('hidden');
    $('settings-path').textContent = state.settingsPath || '';
    renderSettingsTabs();
    renderSettingsBody();
    try {
      const res = await api('/api/settings');
      state.settings = res.settings;
      state.settingsDefaults = res.defaults;
      state.settingsPath = res.path || state.settingsPath;
      $('settings-path').textContent = state.settingsPath;
      applyThemePreference();
      renderSettingsBody();
    } catch (e) { toast('读取设置失败：' + (e.message || ''), true); }
  }

  function closeSettingsModal() { $('settings-modal').classList.add('hidden'); }

  async function resetAllSettings() {
    if (!confirm('确定把所有设置恢复为默认值吗？下载预设会保留。')) return;
    const draft = cloneJSON(state.settingsDefaults);
    draft.presets = (state.settings && state.settings.presets) ? cloneJSON(state.settings.presets) : [];
    await persistSettingsDraft(draft, { rerender: true, forceForm: true, toast: '已恢复全部默认设置' });
  }

  async function exportDiagnostics() {
    try {
      const res = await api('/api/settings/diagnostics', { method: 'POST' });
      if (res.ok) {
        appendLog('诊断信息已导出：' + res.path, { progress: false });
        try { await navigator.clipboard.writeText(res.text || ''); toast('诊断信息已导出并复制到剪贴板：' + res.path); } catch (_) { toast('诊断信息已导出：' + res.path); }
      } else toast(res.error || '导出诊断信息失败', true);
    } catch (e) { toast(e.message || '导出诊断信息失败', true); }
  }

  function buildTaskDefaultsFromSettings() {
    return state.settings ? buildTaskDefaults(state.settings) : null;
  }

  function notifyJobFinished(job, status) {
    const st = state.settings;
    if (!st) return;
    if (st.general.completion_notify) {
      const title = status === 'done' ? 'bili-dl 下载完成' : (status === 'failed' ? 'bili-dl 下载失败' : 'bili-dl 任务已停止');
      const body = job.title || '下载任务';
      try {
        if (window.Notification && Notification.permission === 'granted') {
          new Notification(title, { body });
        }
      } catch (_) { /* ignore */ }
    }
    if (status === 'done' && st.general.completion_open_dir && job.output) {
      api('/api/open', { method: 'POST', body: { path: job.output } }).catch(() => {});
    }
  }

  /* ---------- logging ---------- */

  function appendLog(line, opts = {}) {
    const panel = $('log-panel');
    const text = line == null ? '' : String(line);
    const atBottom = panel.scrollHeight - panel.scrollTop - panel.clientHeight < 56;
    let next = panel.textContent;
    if (next && !next.endsWith('\n')) next += '\n';
    next += text + '\n';
    if (next.length > 180000) next = next.slice(-140000);
    panel.textContent = next;
    if (opts.scroll !== false && atBottom) panel.scrollTop = panel.scrollHeight;
  }

  function appendBlock(raw) {
    if (!raw) return;
    const lines = String(raw).replace(/\r\n/g, '\n').split('\n');
    while (lines.length && lines[lines.length - 1] === '') lines.pop();
    lines.forEach((line) => appendLog(line));
  }

  /* ---------- preview ---------- */

  function isLiveTarget(raw) {
    const t = String(raw || '').trim().replace(/^["']|["']$/g, '');
    if (!t) return false;
    if (/^live:/i.test(t)) return true;
    if (/^\d+$/.test(t)) return true;
    return /live\.bilibili\.com/i.test(t);
  }

  function isLiveMode() {
    if (state.info && String(state.info.type || '').includes('直播')) return true;
    if (state.formats && String(state.formats.type || '').includes('直播')) return true;
    return getTargets().some(isLiveTarget);
  }

  function getMode() {
    const live = isLiveMode();
    const video = live ? true : $('video').checked;
    return { live, video, audioOnly: !live && !video };
  }

  function makeJobTitle(targets) {
    const list = targets || getTargets();
    let title = '';
    const first = list[0] || '';
    if (state.targetQueried && first === state.targetQueried) {
      title = (state.info && state.info.title) || (state.formats && state.formats.title) || '';
    }
    if (!title) title = first || '下载任务';
    if (list.length > 1) title += ` 等 ${list.length} 个链接`;
    return title;
  }

  function collectRequest() {
    const mode = getMode();
    const live = mode.live;
    const audioOnly = mode.audioOnly;
    let audio = $('audio').value || 'auto';
    if (live || (audioOnly && audio === 'none')) audio = 'auto';
    const all = !live && $('all').checked;
    const subtitle = !live && $('subtitle').checked;
    const embed = !live && !audioOnly && $('embed-subtitle').checked;
    const danmaku = !live && !audioOnly && $('danmaku').checked;
    return {
      target: $('targets').value,
      title: makeJobTitle(),
      quality: $('quality').value || 'best',
      codec: $('codec').value || 'auto',
      audio,
      part: (live || all) ? '' : $('part').value,
      all,
      include_extras: all && $('include-extras').checked,
      audio_only: audioOnly,
      container: $('container').value || 'mp4',
      audio_format: audioOnly ? ($('audio-format').value || '') : '',
      output: $('output').value,
      subtitle,
      sub_lang: (subtitle || embed) ? $('sub-lang').value : '',
      embed_subtitle: embed,
      cover: $('cover').checked,
      danmaku,
      danmaku_format: danmaku ? ($('danmaku-format').value || 'xml') : 'xml',
      save_info: $('save-info').checked,
      jobs: parseInt($('jobs').value, 10) || 1,
      retries: parseInt($('retries').value, 10) || 0,
      overwrite: $('overwrite').checked,
      keep_temp: $('keep-temp').checked,
      duration: live ? $('duration').value : '',
      live_format: live ? ($('live-format').value || 'ts') : 'ts',
      wait_live: live ? $('wait-live').checked : false,
    };
  }

  function updatePreview() {
    clearTimeout(state.previewTimer);
    state.previewTimer = setTimeout(async () => {
      const panel = $('cmd-panel');
      const req = collectRequest();
      if (!req.target.trim()) {
        panel.textContent = '输入链接后会自动生成完整的 bilidl 命令预览…';
        return;
      }
      try {
        const res = await api('/api/preview', { method: 'POST', body: req });
        if (res.ok) {
          state.previewCopy = res.command || '';
          panel.textContent = '# 结构化参数预览（JSON，不会直接执行）\n' + res.command + '\n';
        } else {
          panel.textContent = '# 参数提示\n' + res.error + '\n';
        }
      } catch (e) {
        panel.textContent = '# 无法生成命令预览：' + e.message + '\n';
      }
    }, 80);
  }

  /* ---------- targets / info / qualities ---------- */

  function extractTargetsFromText(raw) {
    const text = String(raw || '').trim();
    if (!text) return [];
    const prefix = '(?:https?:\\/\\/)?(?:[a-z0-9-]+\\.)*(?:bilibili\\.com|b23\\.tv|bili2233\\.cn|bili22\\.cn|bili33\\.cn)\\/[^\\s"\'<>，。；、）)】]+';
    const special = '(?:cheese|up|space|fav|favlist|season|live):[^\\s"\'<>，。；、）)】]+';
    const ids = '(?:BV[0-9A-Za-z]{10}|av[0-9]+|ep[0-9]+|ss[0-9]+)';
    const re = new RegExp(prefix + '|' + special + '|' + ids, 'gi');
    const out = [];
    const seen = new Set();
    let m;
    while ((m = re.exec(text)) !== null) {
      let value = m[0].replace(/[.,!?;:，。；、）)】"']+$/g, '');
      if (!value) continue;
      const key = value.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(value);
    }
    if (!out.length && /^[0-9]+$/.test(text)) out.push(text);
    return out;
  }

  function getTargets() {
    const raw = $('targets').value;
    const extracted = extractTargetsFromText(raw);
    if (extracted.length) return extracted;
    return raw.trim().split(/\s+/).map((t) => t.replace(/^["']|["']$/g, '')).filter(Boolean);
  }

  function getFirstTarget() {
    const t = getTargets();
    return t.length ? t[0] : '';
  }

  function resetPerTarget() {
    state.info = null;
    state.formats = null;
    state.targetQueried = '';
    state.episodeAnchor = 0;
    renderInfoCard();
    applyQualitiesFromState([]);
  }

  function currentQualities() {
    if (state.formats && state.formats.qualities && state.formats.qualities.length) return state.formats.qualities;
    if (state.info && state.info.qualities && state.info.qualities.length) return state.info.qualities;
    return [];
  }

  function setQualityOptions(qualities) {
    const sel = $('quality');
    const prev = sel.value || 'best';
    sel.textContent = '';
    const best = document.createElement('option');
    best.value = 'best';
    best.textContent = 'best · 自动（最高可用画质）';
    sel.appendChild(best);
    if (qualities && qualities.length) {
      qualities.forEach((q) => {
        const opt = document.createElement('option');
        opt.value = String(q.qn);
        opt.textContent = `${q.desc} · qn ${q.qn}${q.selected ? '（默认推荐）' : ''}`;
        sel.appendChild(opt);
      });
    } else {
      STATIC_QUALITIES.forEach(([value, label]) => {
        const opt = document.createElement('option');
        opt.value = value;
        opt.textContent = label;
        sel.appendChild(opt);
      });
    }
    const values = Array.from(sel.options).map((o) => o.value);
    if (prev && !values.includes(prev)) {
      const extra = document.createElement('option');
      extra.value = prev;
      extra.textContent = prev + ' · 来自设置默认';
      sel.appendChild(extra);
    }
    sel.value = prev || 'best';
  }

  function renderQualityChips(qualities) {
    const wrap = $('quality-chips');
    wrap.textContent = '';
    const bestBtn = document.createElement('button');
    bestBtn.type = 'button';
    bestBtn.className = 'q-chip best-chip';
    bestBtn.dataset.q = 'best';
    bestBtn.textContent = 'best · 自动最高';
    wrap.appendChild(bestBtn);

    qualities.forEach((q) => {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'q-chip';
      btn.dataset.q = String(q.qn);
      const desc = document.createElement('span');
      desc.textContent = q.desc;
      const qn = document.createElement('span');
      qn.className = 'q-qn';
      qn.textContent = `qn=${q.qn}${q.selected ? ' · 默认' : ''}`;
      btn.append(desc, qn);
      wrap.appendChild(btn);
    });

    wrap.querySelectorAll('.q-chip').forEach((btn) => {
      btn.addEventListener('click', () => {
        if (btn.disabled) return;
        const val = btn.dataset.q;
        const sel = $('quality');
        if (Array.from(sel.options).some((o) => o.value === val)) {
          sel.value = val;
          syncQualityChips();
          updatePreview();
        }
      });
    });
    syncQualityChips();
    syncControls();
  }

  function syncQualityChips() {
    const val = $('quality').value || 'best';
    $('quality-chips').querySelectorAll('.q-chip').forEach((chip) => {
      chip.classList.toggle('active', chip.dataset.q === val);
    });
  }

  function updateQualityHint() {
    const hint = $('quality-hint');
    const mode = getMode();
    if (mode.live) {
      hint.textContent = '直播模式：录制时长 / 临时格式 / 等待开播在「高级选项」中';
      return;
    }
    if (mode.audioOnly) {
      hint.textContent = '仅音频模式：不下载视频，画质 / 编码 / 内嵌字幕 / 弹幕不可用';
      return;
    }
    const qs = currentQualities();
    if (qs.length) {
      hint.textContent = `该视频实际可用 ${qs.length} 种清晰度 · 默认 best 自动选最高可用`;
    } else if (state.targetQueried) {
      hint.textContent = '未解析到清晰度列表，可使用 best 或手动选择画质';
    } else {
      hint.textContent = '默认 best：自动选择该视频最高可用画质';
    }
  }

  function applyQualitiesFromState(forcedQualities) {
    const qualities = forcedQualities !== undefined ? forcedQualities : currentQualities();
    setQualityOptions(qualities);
    renderQualityChips(qualities);
    updateQualityHint();

    const defaultEl = $('quality-default');
    if (!qualities.length) {
      defaultEl.textContent = '';
    } else if (state.info && state.info.default_best) {
      defaultEl.textContent = '默认 best：' + state.info.default_best;
    } else {
      const selected = qualities.find((q) => q.selected) || qualities[0];
      defaultEl.textContent = `默认 best：qn=${selected.qn} ${selected.desc}`;
    }
    syncControls();
  }

  function episodeItems() {
    return (state.info && Array.isArray(state.info.items)) ? state.info.items : [];
  }

  function parseSelectionSpec(spec, max) {
    const set = new Set();
    String(spec || '').split(',').forEach((chunk) => {
      const s = chunk.trim();
      if (!s) return;
      let m = s.match(/^(\d+)$/);
      if (m) {
        const n = parseInt(m[1], 10);
        if (n >= 1 && n <= max) set.add(n);
        return;
      }
      m = s.match(/^(\d+)\s*-\s*(\d+)$/);
      if (m) {
        let a = parseInt(m[1], 10);
        let b = parseInt(m[2], 10);
        if (a > b) { const t = a; a = b; b = t; }
        for (let i = Math.max(1, a); i <= Math.min(max, b); i++) set.add(i);
        return;
      }
      m = s.match(/^(\d+)\s*-$/);
      if (m) {
        const a = Math.max(1, parseInt(m[1], 10));
        for (let i = a; i <= max; i++) set.add(i);
      }
    });
    return set;
  }

  function formatSelectionSpec(set, max) {
    const arr = [...set].filter((n) => n >= 1 && n <= max).sort((a, b) => a - b);
    if (!arr.length) return '';
    const parts = [];
    let start = arr[0];
    let prev = arr[0];
    for (let i = 1; i <= arr.length; i++) {
      const cur = arr[i];
      if (cur === prev + 1) {
        prev = cur;
        continue;
      }
      if (start === prev) parts.push(String(start));
      else if (prev === start + 1) parts.push(String(start), String(prev));
      else parts.push(`${start}-${prev}`);
      start = prev = cur;
    }
    return parts.join(',');
  }

  function parseEpisodeItem(text, pos) {
    const raw = String(text || '').trim();
    const m = raw.match(/^\[(\d+)\/(\d+)\]\s*(.*)$/);
    if (m) return { index: parseInt(m[1], 10), text: m[3] || raw };
    return { index: pos + 1, text: raw };
  }

  function syncEpisodeSelection() {
    const list = $('episodes');
    const wrap = $('episodes-wrap');
    if (!list || !wrap) return;
    const total = episodeItems().length;
    const allChecked = !isLiveMode() && $('all').checked;
    const selected = parseSelectionSpec($('part').value, total);
    list.querySelectorAll('.episode-item').forEach((el) => {
      const idx = parseInt(el.dataset.index || '0', 10);
      const on = allChecked || selected.has(idx);
      el.classList.toggle('selected', on);
      el.setAttribute('aria-pressed', on ? 'true' : 'false');
      const mark = el.querySelector('.episode-box');
      if (mark) mark.textContent = on ? '✓' : '';
    });
    const meta = $('episodes-meta');
    if (meta) {
      if (allChecked) meta.textContent = `已选全部 ${total} 项`;
      else if (selected.size) meta.textContent = `已选 ${selected.size} / ${total} 项`;
      else meta.textContent = `共 ${total} 项 · 点击即可选择`;
    }
  }

  function setEpisodeSelection(set) {
    const total = episodeItems().length;
    $('part').value = formatSelectionSpec(set, total);
    syncControls();
    syncEpisodeSelection();
    updatePreview();
  }

  function toggleEpisode(index, shiftKey) {
    const total = episodeItems().length;
    if (!total) return;
    if (!isLiveMode() && $('all').checked) {
      $('all').checked = false;
      state.episodeAnchor = index;
      setEpisodeSelection(new Set([index]));
      return;
    }
    const set = parseSelectionSpec($('part').value, total);
    if (shiftKey && state.episodeAnchor) {
      const a = Math.min(state.episodeAnchor, index);
      const b = Math.max(state.episodeAnchor, index);
      for (let i = a; i <= b; i++) set.add(i);
    } else if (set.has(index)) {
      set.delete(index);
    } else {
      set.add(index);
    }
    state.episodeAnchor = index;
    setEpisodeSelection(set);
  }

  function renderInfoCard() {
    const info = state.info || {};
    const fmt = state.formats || {};
    const hasData = Boolean(info.title || fmt.title || (info.qualities && info.qualities.length) || (fmt.qualities && fmt.qualities.length));
    $('info-empty').classList.toggle('hidden', hasData);
    $('info-content').classList.toggle('hidden', !hasData);
    if (!hasData) {
      $('episodes-wrap').classList.add('hidden');
      return;
    }

    $('info-title').textContent = info.title || fmt.title || '未命名内容';
    const typeEl = $('info-type');
    const type = info.type || fmt.type || '';
    typeEl.textContent = type;
    typeEl.classList.toggle('hidden', !type);

    $('info-up').textContent = info.up ? `UP / 主播：${info.up}` : '';
    const n = info.item_count || (info.items ? info.items.length : 0);
    $('info-count').textContent = n > 1 ? `共 ${n} 个可选条目` : '';

    const episodes = $('episodes');
    const wrap = $('episodes-wrap');
    episodes.textContent = '';
    const items = episodeItems();
    if (items.length > 1) {
      items.forEach((it, pos) => {
        const parsed = parseEpisodeItem(it, pos);
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'episode-item';
        btn.dataset.index = String(parsed.index);
        const box = document.createElement('span');
        box.className = 'episode-box';
        const num = document.createElement('span');
        num.className = 'episode-num';
        num.textContent = '#' + parsed.index;
        const txt = document.createElement('span');
        txt.className = 'episode-text';
        txt.textContent = parsed.text;
        btn.append(box, num, txt);
        btn.addEventListener('click', (e) => toggleEpisode(parsed.index, e.shiftKey));
        episodes.appendChild(btn);
      });
      wrap.classList.remove('hidden');
      syncEpisodeSelection();
    } else {
      wrap.classList.add('hidden');
    }
  }

  function onTargetEdited() {
    const first = getFirstTarget();
    if (state.targetQueried && first !== state.targetQueried) {
      resetPerTarget();
    }
    syncControls();
    updatePreview();
  }

  async function queryData(kind) {
    if (state.queryBusy || state.starting) return;
    const target = getFirstTarget();
    if (!target) {
      toast('请先输入视频链接或 ID', true);
      $('targets').focus();
      return;
    }
    if (state.targetQueried && target !== state.targetQueried) resetPerTarget();
    setQueryBusy(true, kind === 'info' ? '正在查询信息…' : '正在获取该视频清晰度…');
    try {
      const res = await api(`/api/${kind}?target=${encodeURIComponent(target)}`);
      if (res.raw) appendBlock(res.raw);
      if (getFirstTarget() !== target) {
        toast('链接已变化，请重新获取该视频的信息与清晰度', true);
        return;
      }
      if (res.ok) {
        if (kind === 'info') state.info = res;
        else state.formats = res;
        state.targetQueried = target;
      } else {
        toast(res.error || (kind === 'info' ? '查询失败' : '获取清晰度失败'), true);
      }
      renderInfoCard();
      applyQualitiesFromState();
      if (res.ok) {
        toast(kind === 'info' ? '视频信息已更新' : '已按该视频实际可用画质更新列表');
      }
    } catch (e) {
      toast(e.message || '请求失败', true);
    } finally {
      setQueryBusy(false, '');
      updatePreview();
    }
  }

  function setQueryBusy(busy, text) {
    state.queryBusy = Boolean(busy);
    if (busy && text) $('target-hint').textContent = text;
    syncControls();
  }

  function updateTargetHint() {
    if (state.queryBusy) return;
    const hint = $('target-hint');
    const ts = getTargets();
    if (!ts.length) {
      hint.textContent = '先输入链接，再查询信息或获取清晰度';
      return;
    }
    if (isLiveMode()) {
      hint.textContent = ts.length > 1
        ? `直播模式：按第 1 个链接查询，共 ${ts.length} 个任务`
        : '直播模式：字幕 / 弹幕不可用，直播选项在「高级选项」';
      return;
    }
    hint.textContent = ts.length > 1
      ? `将查询第 1 个链接；下载会处理全部 ${ts.length} 个`
      : '支持 b23.tv 短链与多链接批量下载';
  }

  /* ---------- jobs / download list ---------- */

  function jobList() {
    return Array.from(state.jobs.values()).sort((a, b) => {
      const ta = Date.parse(a.created_at || a.started_at || 0) || 0;
      const tb = Date.parse(b.created_at || b.started_at || 0) || 0;
      if (tb !== ta) return tb - ta;
      return String(b.id || '').localeCompare(String(a.id || ''));
    });
  }

  function jobStatus(j) {
    if (!j) return '';
    if (['queued', 'running', 'done', 'stopped', 'failed'].includes(j.status)) return j.status;
    if (j.running) return 'running';
    if (!j.finished_at) return 'queued';
    if (j.exit_code === 0) return 'done';
    if (j.exit_code === 130) return 'stopped';
    return 'failed';
  }

  function isJobBusy(j) {
    const st = jobStatus(j);
    return st === 'queued' || st === 'running';
  }

  function activeRunningJob() {
    return jobList().find((j) => jobStatus(j) === 'running') || null;
  }

  function selectedJob() {
    return state.selectedJobId ? (state.jobs.get(state.selectedJobId) || null) : null;
  }

  function displayJob() {
    return activeRunningJob() || selectedJob() || jobList()[0] || null;
  }

  function hasBusyJobs() {
    return jobList().some(isJobBusy);
  }

  function upsertJob(job) {
    if (!job || !job.id) return;
    const prev = state.jobs.get(job.id) || {};
    const next = Object.assign({}, prev, job);
    if (job.progress) next.progress = job.progress;
    else if (prev.progress) next.progress = prev.progress;
    state.jobs.set(job.id, next);
  }

  function jobPct(j) {
    if (!j) return -1;
    if (jobStatus(j) === 'done') return 100;
    const p = j.progress;
    if (p && Number.isFinite(Number(p.percent)) && Number(p.percent) >= 0) {
      return Math.max(0, Math.min(100, Math.round(Number(p.percent))));
    }
    return -1;
  }

  function stageIndeterminate(p) {
    if (!p) return true;
    return ['resolving', 'preparing', 'extras', 'merge'].includes(p.stage || '');
  }

  function fmtBytes(n) {
    n = Number(n) || 0;
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    if (n < 1024 * 1024 * 1024) return `${(n / 1048576).toFixed(1)} MB`;
    return `${(n / 1073741824).toFixed(2)} GB`;
  }

  function fmtClock(ms) {
    ms = Math.max(0, Number(ms) || 0);
    const total = Math.floor(ms / 1000);
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const mm = String(m).padStart(2, '0');
    const ss = String(s).padStart(2, '0');
    return h > 0 ? `${h}:${mm}:${ss}` : `${mm}:${ss}`;
  }

  function fmtTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return d.toLocaleTimeString('zh-CN', { hour12: false });
  }

  function jobProgressDetail(j) {
    const p = j && j.progress;
    if (!p) return '';
    const parts = [];
    const stage = p.stage || '';
    if (stage === 'recording') {
      if (p.elapsed_ms > 0) {
        let t = fmtClock(p.elapsed_ms);
        if (p.total_ms > 0) t += ' / ' + fmtClock(p.total_ms);
        parts.push(t);
      }
      if (p.label) parts.push(p.label);
    } else if (stage === 'download' && p.label) {
      parts.push(p.label);
    }
    if ((p.total || 0) > 1) {
      const cur = Math.min(Math.max(p.item || 1, 1), p.total);
      parts.push(`第 ${cur}/${p.total} 项`);
      if (p.completed > 0) parts.push(`已完成 ${p.completed}`);
    }
    if (p.bytes > 0) {
      if (p.total_bytes > 0) parts.push(`${fmtBytes(p.bytes)} / ${fmtBytes(p.total_bytes)}`);
      else parts.push(fmtBytes(p.bytes));
      if (p.speed_bps > 0) parts.push(fmtBytes(p.speed_bps) + '/s');
    }
    return parts.join(' · ');
  }

  function jobFinishedDetail(j) {
    const st = jobStatus(j);
    const parts = [];
    const p = j.progress;
    if (st === 'done' && p && p.total > 1) parts.push(`共 ${p.total} 项`);
    if (st === 'failed' && Number.isFinite(Number(j.exit_code))) parts.push(`退出码 ${j.exit_code}`);
    const t = fmtTime(j.finished_at);
    if (t) parts.push(t);
    return parts.join(' · ');
  }

  function renderJob() {
    const bar = $('progress-bar');
    const label = $('job-label');
    const detailEl = $('job-detail');
    const j = displayJob();
    if (!j) {
      label.textContent = '就绪';
      detailEl.textContent = '';
      bar.className = 'progress-bar';
      bar.style.transform = '';
      return;
    }
    const st = jobStatus(j);
    const p = j.progress || null;
    const pct = jobPct(j);

    if (st === 'running') {
      const stopRequested = Boolean(j.stop_requested);
      const indeterminate = pct < 0 || stageIndeterminate(p);
      if (stopRequested) {
        label.textContent = '正在停止…';
      } else if (indeterminate) {
        label.textContent = (p && p.label) || '正在准备下载…';
      } else {
        label.textContent = (p && p.stage === 'recording' ? '正在录制' : '正在下载') + ` · ${pct}%`;
      }
      if (indeterminate) {
        bar.className = 'progress-bar running';
        bar.style.transform = '';
      } else {
        bar.className = 'progress-bar running determinate';
        bar.style.transform = `translateX(-${100 - pct}%)`;
      }
      detailEl.textContent = jobProgressDetail(j);
      return;
    }
    bar.style.transform = '';
    if (st === 'queued') {
      label.textContent = '排队中';
      const queued = jobList().filter((x) => jobStatus(x) === 'queued');
      const pos = Math.max(1, queued.findIndex((x) => x.id === j.id) + 1);
      detailEl.textContent = `队列第 ${pos} 位 · 等待开始`;
      bar.className = 'progress-bar';
      return;
    }
    if (st === 'done') {
      label.textContent = '下载完成';
      bar.className = 'progress-bar done';
    } else if (st === 'stopped') {
      label.textContent = '已停止';
      bar.className = 'progress-bar stopped';
    } else {
      label.textContent = `任务失败（退出码 ${j.exit_code}）`;
      bar.className = 'progress-bar error';
    }
    detailEl.textContent = jobFinishedDetail(j);
  }

  function makeJobAction(text, cls, handler) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'job-action' + (cls ? ' ' + cls : '');
    btn.textContent = text;
    btn.addEventListener('click', (ev) => {
      ev.stopPropagation();
      handler(ev);
    });
    return btn;
  }

  function statusLabel(j) {
    const st = jobStatus(j);
    if (st === 'queued') return '排队中';
    if (st === 'running') {
      if (j.stop_requested) {
        const pg = j.progress || {};
        if (pg.stage === 'merge' || pg.stage === 'finalize') return '正在封装';
        return '正在停止';
      }
      return '下载中';
    }
    if (st === 'done') return '已完成';
    if (st === 'stopped') return '已停止';
    return '失败';
  }

  function buildJobRow(j) {
    const st = jobStatus(j);
    const pct = jobPct(j);
    const row = document.createElement('div');
    row.className = 'job-item state-' + st + (j.id === state.selectedJobId ? ' selected' : '');
    row.dataset.jobId = j.id;
    row.tabIndex = 0;
    row.setAttribute('role', 'button');
    row.title = j.title || j.command || '下载任务';
    row.addEventListener('click', () => selectJob(j.id));
    row.addEventListener('keydown', (ev) => {
      if (ev.target !== row) return;
      if (ev.key === 'Enter' || ev.key === ' ') {
        ev.preventDefault();
        selectJob(j.id);
      }
    });

    const top = document.createElement('div');
    top.className = 'job-row';
    const badge = document.createElement('span');
    badge.className = 'job-status ' + st;
    badge.textContent = statusLabel(j);
    const title = document.createElement('div');
    title.className = 'job-title';
    title.textContent = j.title || '下载任务';
    const actions = document.createElement('div');
    actions.className = 'job-actions';
    if (st === 'queued') {
      actions.appendChild(makeJobAction('取消排队', 'danger', () => stopJob(j.id)));
    } else if (st === 'running') {
      const stopBtn = makeJobAction(j.stop_requested ? '强制停止' : '停止', 'danger', () => stopJob(j.id));
      actions.appendChild(stopBtn);
    } else {
      if (j.output) {
        actions.appendChild(makeJobAction('打开目录', '', () => openJobDir(j)));
      }
      actions.appendChild(makeJobAction('移除', '', () => removeJob(j.id)));
    }
    top.append(badge, title, actions);

    const meta = document.createElement('div');
    meta.className = 'job-meta';
    const left = document.createElement('span');
    left.className = 'job-meta-left';
    if (st === 'queued') {
      left.textContent = `创建于 ${fmtTime(j.created_at)} · 等待开始`;
    } else if (st === 'running') {
      left.textContent = jobProgressDetail(j) || (j.progress && j.progress.label) || (j.stop_requested ? '正在停止任务，等待收尾…' : '正在准备下载…');
    } else {
      left.textContent = jobFinishedDetail(j) || statusLabel(j);
    }
    const right = document.createElement('span');
    right.className = 'job-meta-right';
    if (st === 'done') right.textContent = '100%';
    else if (st === 'running' && pct >= 0 && !stageIndeterminate(j.progress)) right.textContent = pct + '%';
    meta.append(left, right);

    const track = document.createElement('div');
    track.className = 'job-track';
    const bar = document.createElement('div');
    bar.className = 'job-track-bar';
    if (st === 'running') {
      if (pct >= 0 && !stageIndeterminate(j.progress)) {
        bar.style.width = pct + '%';
      } else {
        track.classList.add('indet');
      }
    } else if (st === 'queued') {
      bar.style.width = '0%';
    } else {
      bar.style.width = '100%';
      bar.classList.add(st);
    }
    track.appendChild(bar);

    row.append(top, meta, track);
    return row;
  }

  function renderJobsList() {
    const jobs = jobList();
    const items = $('job-items');
    const listEl = $('job-list');
    const scrollTop = listEl.scrollTop;
    items.textContent = '';
    $('job-empty').classList.toggle('hidden', jobs.length > 0);
    $('jobs-count').textContent = String(jobs.length);
    const navJobs = $('nav-jobs-count');
    if (navJobs) {
      navJobs.textContent = jobs.length > 99 ? '99+' : String(jobs.length);
      navJobs.classList.toggle('hidden', jobs.length === 0);
    }
    const busy = jobs.filter(isJobBusy).length;
    $('jobs-summary').textContent = jobs.length
      ? `${busy ? busy + ' 个进行中 · ' : ''}共 ${jobs.length} 个任务`
      : '暂无下载任务';
    $('clear-finished-btn').disabled = !jobs.some((j) => !isJobBusy(j));
    jobs.forEach((j) => items.appendChild(buildJobRow(j)));
    listEl.scrollTop = scrollTop;
    const dj = displayJob();
    const bar = $('progress-bar');
    const btnLabel = $('download-btn-label');
    if (btnLabel) btnLabel.textContent = jobs.some(isJobBusy) ? '加入队列' : '开始下载';
    if (dj && bar) renderJob();
  }

  function resetLogPanelForNoJob() {
    state.logLoadSeq += 1;
    $('log-selected').textContent = '暂无任务';
    $('log-panel').textContent = '欢迎使用 bilidl 下载器。粘贴链接后可查询信息、获取该视频实际可用清晰度并下载。';
  }

  async function loadJobLog(id, fallbackText) {
    const seq = ++state.logLoadSeq;
    let detail = null;
    try { detail = await api('/api/job/' + encodeURIComponent(id)); } catch (_) { /* keep current panel */ }
    if (seq !== state.logLoadSeq || state.selectedJobId !== id) return;
    if (detail && detail.ok && detail.job) {
      upsertJob(detail.job);
      renderJobsList();
      renderJob();
    }
    const job = state.jobs.get(id);
    let lines = detail && detail.job && Array.isArray(detail.job.lines) ? detail.job.lines.slice() : [];
    if (!lines.length) {
      if (fallbackText) lines = [fallbackText];
      else if (job && jobStatus(job) === 'queued') lines = ['任务已加入队列，等待前一个任务完成…'];
      else if (job && jobStatus(job) === 'running') lines = ['任务已启动，正在等待日志输出…'];
      else lines = [''];
    }
    const panel = $('log-panel');
    panel.textContent = lines.join('\n');
    if (panel.textContent) panel.textContent += '\n';
    panel.scrollTop = panel.scrollHeight;
  }

  async function selectJob(id, opts = {}) {
    if (!state.jobs.has(id)) return;
    state.selectedJobId = id;
    const j = state.jobs.get(id);
    $('log-selected').textContent = (j && (j.title || j.command)) || '下载任务';
    if (!opts.keepTab && state.logTab !== 'log') setLogTab('log');
    renderJobsList();
    renderJob();
    syncControls();
    await loadJobLog(id);
  }

  async function refreshJobs(preferSelected = true) {
    try {
      const res = await api('/api/jobs');
      const map = new Map();
      (res.jobs || []).forEach((j) => map.set(j.id, j));
      state.jobs = map;
      for (const id of Array.from(state.finishedJobs)) {
        if (!map.has(id)) state.finishedJobs.delete(id);
      }
      if (!state.selectedJobId || !state.jobs.has(state.selectedJobId)) {
        const first = activeRunningJob() || jobList()[0] || null;
        if (first) {
          state.selectedJobId = first.id;
          $('log-selected').textContent = first.title || '下载任务';
          renderJobsList();
          renderJob();
          syncControls();
          await loadJobLog(first.id);
          return;
        }
        state.selectedJobId = '';
        resetLogPanelForNoJob();
      } else if (preferSelected) {
        const cur = state.jobs.get(state.selectedJobId);
        $('log-selected').textContent = (cur && (cur.title || cur.command)) || '下载任务';
      }
      renderJobsList();
      renderJob();
      syncControls();
    } catch (_) { /* keep local list if endpoint unavailable */ }
  }

  function onJobFinished(job) {
    if (!job || state.finishedJobs.has(job.id) || isJobBusy(job)) return;
    state.finishedJobs.add(job.id);
    const st = jobStatus(job);
    const title = job.title || '下载任务';
    if (st === 'done') {
      toast(`下载完成：${title}`);
    } else if (st === 'stopped') {
      toast(`任务已停止：${title}`);
    } else {
      toast(`任务失败：${title}（退出码 ${job.exit_code}）`, true);
    }
    notifyJobFinished(job, st);
  }

  function handleEvent(msg) {
    if (!msg || !msg.type) return;
    if (msg.type === 'log') {
      if (msg.job && msg.job === state.selectedJobId) appendLog(msg.line);
      return;
    }
    if (msg.type === 'progress') {
      const j = state.jobs.get(msg.job);
      if (!j) return;
      j.progress = msg.progress;
      state.jobs.set(j.id, j);
      renderJobsList();
      const dj = displayJob();
      if (dj && dj.id === j.id) renderJob();
      return;
    }
    if (msg.type === 'job') {
      const incoming = msg.job;
      if (!incoming || !incoming.id) return;
      upsertJob(incoming);
      renderJobsList();
      renderJob();
      syncControls();
      if (!isJobBusy(incoming)) onJobFinished(state.jobs.get(incoming.id) || incoming);
    }
    if (msg.type === 'subscription') {
      if (state.subRefreshTimer) clearTimeout(state.subRefreshTimer);
      state.subRefreshTimer = setTimeout(() => {
        state.subRefreshTimer = null;
        loadSubscriptions(true);
        refreshJobs().catch(() => {});
      }, 120);
      if (Number(msg.enqueued) > 0) {
        toast(`订阅更新：发现 ${msg.found} 个新视频，已自动加入下载队列`);
      }
    }
  }

  function connectEvents() {
    if (!token) return;
    const es = new EventSource('/api/events?token=' + encodeURIComponent(token));
    es.onmessage = (ev) => {
      try { handleEvent(JSON.parse(ev.data)); } catch (_) { /* ignore malformed event */ }
    };
  }

  async function startDownload() {
    if (state.starting || state.queryBusy) return;
    if (!getTargets().length) {
      toast('请先输入视频链接或 ID', true);
      $('targets').focus();
      return;
    }
    const req = collectRequest();
    if (req.audio_only && req.audio === 'none') {
      toast('不下载视频时必须保留音频，音轨不能选 none', true);
      return;
    }
    state.starting = true;
    syncControls();
    try {
      const res = await api('/api/download', { method: 'POST', body: req });
      const job = res.job;
      upsertJob(job);
      state.selectedJobId = job.id;
      $('log-selected').textContent = job.title || '下载任务';
      const st = jobStatus(job);
      $('log-panel').textContent = st === 'queued'
        ? '任务已加入队列，等待前一个任务完成…\n'
        : '任务已启动，正在等待日志输出…\n';
      state.logLoadSeq += 1;
      setLogTab('log');
      state.starting = false;
      renderJobsList();
      renderJob();
      syncControls();
      toast((st === 'queued' ? '已加入下载队列' : '已开始下载') + (state.view !== 'jobs' ? '，可在「下载列表」查看' : ''));
      // Catch up on any lines produced before this browser selected the job.
      loadJobLog(job.id).catch(() => {});
    } catch (e) {
      state.starting = false;
      toast(e.message || '启动下载失败', true);
      renderJob();
      syncControls();
    }
  }

  async function stopJob(id) {
    const j = state.jobs.get(id);
    if (!j || !isJobBusy(j) || j.stop_requested) return;
    const wasQueued = jobStatus(j) === 'queued';
    try {
      const res = await api(`/api/job/${encodeURIComponent(id)}/stop`, { method: 'POST' });
      if (res && res.job) upsertJob(res.job);
      renderJobsList();
      renderJob();
      syncControls();
      if (state.selectedJobId === id) {
        appendLog(wasQueued ? '已取消排队。' : '正在停止任务，等待成片封装…', { progress: false });
      }
      toast(wasQueued ? '已取消排队' : '正在停止任务');
    } catch (e) {
      toast(e.message || '停止失败', true);
    }
  }

  async function stopDownload() {
    const j = activeRunningJob();
    if (!j) return;
    await stopJob(j.id);
  }

  async function openJobDir(j) {
    if (!j) return;
    try {
      const res = await api('/api/open', { method: 'POST', body: { path: j.output || '' } });
      if (res.ok) toast('已打开输出目录');
      else toast(res.error || '打开目录失败', true);
    } catch (e) { toast(e.message || '打开目录失败', true); }
  }

  async function removeJob(id) {
    const j = state.jobs.get(id);
    if (!j || isJobBusy(j)) return;
    try {
      await api('/api/job/' + encodeURIComponent(id), { method: 'DELETE' });
      state.jobs.delete(id);
      state.finishedJobs.delete(id);
      if (state.selectedJobId === id) {
        const next = activeRunningJob() || jobList()[0] || null;
        if (next) {
          state.selectedJobId = next.id;
          $('log-selected').textContent = next.title || '下载任务';
          await loadJobLog(next.id);
        } else {
          state.selectedJobId = '';
          resetLogPanelForNoJob();
        }
      }
      renderJobsList();
      renderJob();
      syncControls();
      toast('已移除任务记录');
    } catch (e) {
      toast(e.message || '移除失败', true);
    }
  }

  async function clearFinishedJobs() {
    try {
      const res = await api('/api/jobs/clear-finished', { method: 'POST' });
      const map = new Map();
      (res.jobs || []).forEach((j) => map.set(j.id, j));
      state.jobs = map;
      if (!state.selectedJobId || !state.jobs.has(state.selectedJobId)) {
        const next = activeRunningJob() || jobList()[0] || null;
        if (next) {
          state.selectedJobId = next.id;
          $('log-selected').textContent = next.title || '下载任务';
          await loadJobLog(next.id);
        } else {
          state.selectedJobId = '';
          resetLogPanelForNoJob();
        }
      }
      renderJobsList();
      renderJob();
      syncControls();
      const n = Number(res.removed) || 0;
      toast(n > 0 ? `已清理 ${n} 个已结束任务` : '没有可清理的已结束任务');
    } catch (e) {
      toast(e.message || '清理失败', true);
    }
  }

  /* ---------- account / login ---------- */

  function setBadge(el, text, cls) {
    el.textContent = '';
    const dot = document.createElement('i');
    dot.className = 'dot';
    const span = document.createElement('span');
    span.textContent = text;
    el.append(dot, span);
    el.className = 'badge ' + cls;
  }

  function normalizeClientAvatarURL(raw) {
    let s = String(raw || '').trim();
    if (!s) return '';
    if (s.startsWith('//')) s = 'https:' + s;
    if (!/^https?:\/\//i.test(s)) return '';
    return s;
  }

  function renderAvatar(loggedIn, name, rawURL) {
    const wrap = $('account-avatar');
    const img = $('account-avatar-img');
    const fallback = $('account-avatar-fallback');
    const initial = loggedIn ? ((name || 'B').trim().slice(0, 1).toUpperCase() || 'B') : 'B';
    fallback.textContent = initial;
    const url = loggedIn ? normalizeClientAvatarURL(rawURL) : '';
    if (!url) {
      state.avatarSeq += 1;
      img.hidden = true;
      img.removeAttribute('src');
      delete img.dataset.src;
      fallback.hidden = false;
      wrap.classList.remove('has-image');
      return;
    }
    if (img.dataset.src === url && img.complete && img.naturalWidth > 0 && !img.hidden) {
      fallback.hidden = true;
      wrap.classList.add('has-image');
      return;
    }
    const seq = ++state.avatarSeq;
    img.hidden = true;
    fallback.hidden = false;
    wrap.classList.remove('has-image');
    img.onload = () => {
      if (seq !== state.avatarSeq || !img.naturalWidth) return;
      img.hidden = false;
      fallback.hidden = true;
      wrap.classList.add('has-image');
    };
    img.onerror = () => {
      if (seq !== state.avatarSeq) return;
      img.hidden = true;
      img.removeAttribute('src');
      delete img.dataset.src;
      fallback.hidden = false;
      wrap.classList.remove('has-image');
    };
    img.dataset.src = url;
    img.src = '/api/avatar?token=' + encodeURIComponent(token) + '&u=' + encodeURIComponent(url);
  }

  function renderStatus(st) {
    const a = st.account || {};
    const nameEl = $('account-name');
    const subEl = $('account-sub');
    const badges = $('account-badges');
    badges.textContent = '';

    if (a.logged_in) {
      nameEl.textContent = a.name || '已登录账号';
      renderAvatar(true, a.name, a.avatar);
      const parts = [];
      if (a.vip_text) parts.push(a.vip_text);
      if (a.cookie_state) parts.push('Cookie ' + a.cookie_state.replace(/^Cookie\s*/, ''));
      if (st.refresh_state) parts.push(st.refresh_state.includes('未保存') ? '未保存 Refresh Token' : '已保存 Refresh Token');
      subEl.textContent = parts.length ? parts.join(' · ') : '本地账号已登录';
      if (a.level) {
        const b = document.createElement('span');
        b.className = 'badge badge-blue';
        b.textContent = `Lv${a.level}`;
        badges.appendChild(b);
      }
      const vip = document.createElement('span');
      const isVip = (a.vip || '').includes('大会员') || (a.vip_text || '').includes('已开通') || (a.vip_text || '').includes('大会员');
      vip.className = 'badge ' + (isVip ? 'badge-vip' : 'badge-soft');
      vip.textContent = isVip ? '大会员' : (a.vip || '普通用户');
      badges.appendChild(vip);
    } else {
      nameEl.textContent = '未登录';
      renderAvatar(false, '', '');
      subEl.textContent = '导入 Cookie、扫码或短信登录以获取大会员画质';
      const b = document.createElement('span');
      b.className = 'badge badge-soft';
      b.textContent = '游客';
      badges.appendChild(b);
    }

    const topAccountBtn = $('top-account-btn');
    if (topAccountBtn) {
      topAccountBtn.classList.toggle('logged', Boolean(a.logged_in));
      const topText = $('top-account-text');
      if (topText) topText.textContent = a.logged_in ? (a.name || '已登录') : '未登录';
      topAccountBtn.title = a.logged_in
        ? `已登录：${a.name || 'B 站账号'} · 点击查看账号`
        : '未登录 · 点击查看账号';
    }

    if (st.ffmpeg_found) {
      setBadge($('ffmpeg-badge'), 'ffmpeg ' + (st.ffmpeg_version || '就绪'), 'badge-muted is-ok');
    } else {
      setBadge($('ffmpeg-badge'), 'ffmpeg 未找到', 'badge-muted is-warn');
    }
    if (st.config_path) {
      $('config-path').textContent = st.config_path;
      $('config-path').title = st.config_path;
    }
    if (!st.ok && st.error) {
      subEl.textContent = '账号状态获取失败：' + st.error;
    }
  }

  async function refreshStatus(showLog = false) {
    try {
      const st = await api('/api/status');
      state.status = st;
      renderStatus(st);
      await refreshAccounts();
      if (showLog && st.raw) appendBlock(st.raw);
      if (!st.ok && showLog) toast(st.error || '状态获取失败', true);
    } catch (e) {
      $('account-name').textContent = '状态获取失败';
      $('account-sub').textContent = e.message || '无法连接本地服务';
      if (showLog) toast(e.message || '状态获取失败', true);
    }
  }

  function renderAccountPool() {
    const listEl = $('account-list');
    const countEl = $('account-count');
    if (!listEl || !countEl) return;
    const list = Array.isArray(state.accounts) ? state.accounts : [];
    countEl.textContent = `${list.length} 个`;
    listEl.textContent = '';
    if (!list.length) {
      const empty = document.createElement('div');
      empty.className = 'account-pool-empty';
      empty.textContent = '暂无已保存账号';
      listEl.appendChild(empty);
      return;
    }
    list.forEach((a) => {
      const row = document.createElement('div');
      row.className = 'account-row' + (a.active ? ' active' : '');
      const main = document.createElement('div');
      main.className = 'account-row-main';
      const name = document.createElement('div');
      name.className = 'account-row-name';
      name.textContent = (a.label || a.name || a.id || '账号') + (a.active ? ' · 当前' : '');
      const meta = document.createElement('div');
      meta.className = 'account-row-meta';
      const bits = [];
      if (a.id) bits.push('UID ' + a.id);
      if (a.logged_in === false) bits.push('未登录');
      if (a.has_refresh) bits.push('可刷新 Cookie');
      meta.textContent = bits.join(' · ') || '已保存';
      main.append(name, meta);
      row.appendChild(main);

      const actions = document.createElement('div');
      actions.className = 'account-row-actions';
      if (!a.active) {
        const useBtn = document.createElement('button');
        useBtn.type = 'button';
        useBtn.className = 'pool-btn';
        useBtn.textContent = '切换';
        useBtn.disabled = state.accountBusy || state.starting || state.queryBusy;
        useBtn.addEventListener('click', () => useAccount(a.id));
        actions.appendChild(useBtn);
      }
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'pool-btn danger';
      delBtn.textContent = '删除';
      delBtn.disabled = state.accountBusy || state.starting || state.queryBusy;
      delBtn.addEventListener('click', () => removeAccount(a));
      actions.appendChild(delBtn);
      row.appendChild(actions);
      listEl.appendChild(row);
    });
  }

  async function refreshAccounts() {
    try {
      const res = await api('/api/accounts');
      if (res && res.ok) state.accounts = res.accounts || [];
      else state.accounts = [];
    } catch (_) {
      state.accounts = [];
    }
    renderAccountPool();
  }

  async function useAccount(ref) {
    if (!ref || state.accountBusy) return;
    state.accountBusy = true;
    renderAccountPool();
    try {
      const res = await api('/api/account/use', { method: 'POST', body: { ref } });
      if (res.output) appendBlock(res.output);
      if (!res.ok) toast(res.error || '切换账号失败', true);
      else toast(res.message || '已切换账号');
      await refreshStatus(false);
    } catch (e) {
      toast(e.message || '切换账号失败', true);
    } finally {
      state.accountBusy = false;
      renderAccountPool();
    }
  }

  async function removeAccount(account) {
    const ref = account && (account.id || account.label);
    if (!ref || state.accountBusy) return;
    const label = account.label || account.name || ref;
    if (!confirm(`确定从账号池删除账号「${label}」？\n删除后本地 Cookie 与 Refresh Token 会被移除。`)) return;
    state.accountBusy = true;
    renderAccountPool();
    try {
      const res = await api('/api/account/remove', { method: 'POST', body: { ref } });
      if (res.output) appendBlock(res.output);
      if (!res.ok) toast(res.error || '删除账号失败', true);
      else toast(res.message || '已删除账号');
      await refreshStatus(false);
    } catch (e) {
      toast(e.message || '删除账号失败', true);
    } finally {
      state.accountBusy = false;
      renderAccountPool();
    }
  }

  async function requestCookieLogin(content, filename) {
    if (!content || !content.trim()) {
      return { ok: false, error: 'Cookie 内容为空' };
    }
    appendLog(`正在使用 ${filename || 'Cookie'} 登录…`, { progress: false });
    try {
      const res = await api('/api/login/cookie', { method: 'POST', body: { content, filename: filename || 'pasted-cookie.txt' } });
      if (res.output) appendBlock(res.output);
      if (!res.ok) {
        return { ok: false, error: res.error || 'Cookie 登录失败', res };
      }
      return { ok: true, res };
    } catch (e) {
      return { ok: false, error: e.message || 'Cookie 登录失败' };
    }
  }

  async function submitCookie(content, filename) {
    if (!content || !content.trim()) {
      toast('Cookie 内容为空', true);
      return false;
    }
    const result = await requestCookieLogin(content, filename);
    if (!result.ok) {
      toast(result.error || 'Cookie 登录失败', true);
      if (result.res && (result.res.success_count || 0) > 0) await refreshStatus(false);
      return false;
    }
    const total = Number(result.res && result.res.total) || 1;
    if (total > 1) toast(`Cookie 批量导入完成：成功 ${result.res.success_count} / ${total} 个账号`);
    else toast('Cookie 登录成功');
    await refreshStatus(false);
    return true;
  }

  async function logout() {
    if (!confirm('确定退出当前账号？如果账号池中还有其他账号，会自动切换到下一个。')) return;
    try {
      const res = await api('/api/logout', { method: 'POST' });
      if (res.output) appendBlock(res.output);
      if (!res.ok) toast(res.error || '退出失败', true);
      else toast('已退出当前账号');
      await refreshStatus(false);
    } catch (e) {
      toast(e.message || '退出失败', true);
    }
  }

  async function refreshCookie() {
    appendLog('正在检查并刷新 Cookie…', { progress: false });
    try {
      const res = await api('/api/refresh', { method: 'POST' });
      if (res.output) appendBlock(res.output);
      if (!res.ok) toast(res.error || '刷新 Cookie 失败', true);
      else toast('Cookie 刷新完成');
      await refreshStatus(false);
    } catch (e) {
      toast(e.message || '刷新 Cookie 失败', true);
    }
  }

  /* ---------- QR login ---------- */

  function clearQRBatchTimer() {
    if (state.qrBatch.nextTimer) {
      clearTimeout(state.qrBatch.nextTimer);
      state.qrBatch.nextTimer = null;
    }
  }

  function qrBatchProgressText(extra) {
    const b = state.qrBatch;
    const ok = Math.max(0, b.done - b.failed);
    const finished = b.done + b.failed;
    const base = `批量进度：已完成 ${finished} / ${b.total}，成功 ${ok}，失败 ${b.failed}`;
    return extra ? `${extra} · ${base}` : base;
  }

  function updateQRBatchUI(extra, cls = '') {
    const b = state.qrBatch;
    const box = $('qr-batch-progress');
    if (!b.active) {
      box.classList.add('hidden');
      box.textContent = '';
      $('qr-title').textContent = '扫码登录哔哩哔哩';
      return;
    }
    $('qr-title').textContent = `批量扫码登录（${b.total} 个账号）`;
    box.classList.remove('hidden');
    box.className = 'batch-progress' + (cls ? ' ' + cls : '');
    box.textContent = qrBatchProgressText(extra);
  }

  function openQRModal() {
    $('qr-modal').classList.remove('hidden');
    $('qr-img').classList.add('hidden');
    $('qr-placeholder').classList.remove('hidden');
    $('qr-placeholder').innerHTML = '<span class="spinner"></span>正在生成二维码…';
    $('qr-message').textContent = '正在生成二维码…';
    $('qr-url').textContent = '';
    $('qr-cancel').disabled = false;
    const b = state.qrBatch;
    if (b.active) {
      const extra = b.waiting ? '等待生成下一个二维码' : (b.done + b.failed > 0 ? '正在继续' : '正在开始');
      updateQRBatchUI(extra);
    } else {
      updateQRBatchUI();
    }
  }

  function stopQRPolling() {
    state.qrPolling = false;
    if (state.qrTimer) {
      clearInterval(state.qrTimer);
      state.qrTimer = null;
    }
  }

  function closeQRModal() {
    stopQRPolling();
    $('qr-modal').classList.add('hidden');
    state.qrId = null;
    $('qr-img').removeAttribute('src');
    const box = $('qr-batch-progress');
    if (box) { box.classList.add('hidden'); box.textContent = ''; }
    $('qr-title').textContent = '扫码登录哔哩哔哩';
  }

  function finishQRBatch() {
    const b = state.qrBatch;
    clearQRBatchTimer();
    b.active = false;
    b.waiting = false;
    stopQRPolling();
    const ok = Math.max(0, b.done - b.failed);
    const failed = b.failed;
    closeQRModal();
    toast(failed > 0 ? `批量扫码结束：成功 ${ok} 个，失败 ${failed} 个` : `批量扫码完成：成功登录 ${ok} 个账号`, failed > 0);
    refreshStatus(false);
  }

  function scheduleNextQRRound(message, failed) {
    const b = state.qrBatch;
    if (!b.active) return;
    if (b.done + b.failed >= b.total) {
      finishQRBatch();
      return;
    }
    const sec = Math.max(0, Math.round(b.delay / 1000));
    $('qr-img').classList.add('hidden');
    $('qr-placeholder').classList.remove('hidden');
    $('qr-placeholder').innerHTML = '<span class="spinner"></span>等待生成下一个二维码…';
    $('qr-url').textContent = '';
    $('qr-cancel').disabled = false;
    $('qr-message').textContent = sec > 0
      ? `${message}，${sec} 秒后自动生成下一个二维码（已完成 ${b.done + b.failed}/${b.total}）`
      : `${message}，即将生成下一个二维码（已完成 ${b.done + b.failed}/${b.total}）`;
    updateQRBatchUI(message, failed ? 'error' : 'success');
    b.waiting = true;
    clearQRBatchTimer();
    b.nextTimer = setTimeout(() => {
      b.nextTimer = null;
      if (!state.qrBatch.active) return;
      b.waiting = false;
      launchQRRound();
    }, Math.max(0, b.delay));
  }

  function onQRBatchSuccess() {
    const b = state.qrBatch;
    if (!b.active) return;
    b.done++;
    b.waiting = false;
    state.qrId = null;
    $('qr-cancel').disabled = false;
    toast(`第 ${b.done - b.failed} 个账号扫码登录成功`);
    refreshStatus(false);
    scheduleNextQRRound(`第 ${b.done + b.failed} 个账号登录成功`, false);
  }

  function onQRBatchFailure(message) {
    const b = state.qrBatch;
    if (!b.active) return;
    stopQRPolling();
    b.failed++;
    b.waiting = false;
    state.qrId = null;
    $('qr-cancel').disabled = false;
    toast(message || '扫码登录失败', true);
    scheduleNextQRRound(message || '扫码登录失败', true);
  }

  function renderQRSnapshot(qr) {
    if (!qr) return;
    $('qr-message').textContent = qr.message || '';
    const img = $('qr-img');
    const ph = $('qr-placeholder');
    if (qr.qr_image) {
      img.src = qr.qr_image;
      img.classList.remove('hidden');
      ph.classList.add('hidden');
    } else {
      img.classList.add('hidden');
      ph.classList.remove('hidden');
    }
    $('qr-url').textContent = qr.url || '';
    if (qr.done) {
      stopQRPolling();
      $('qr-cancel').disabled = true;
      if (qr.ok) {
        if (state.qrBatch.active) {
          onQRBatchSuccess();
          return;
        }
        toast('扫码登录成功');
        refreshStatus(false);
        setTimeout(() => {
          if (!state.qrPolling && !state.qrBatch.active) closeQRModal();
        }, 1100);
      } else {
        if (state.qrBatch.active) {
          onQRBatchFailure(qr.message || '扫码登录失败');
          return;
        }
        toast(qr.message || '扫码登录失败', true);
      }
    }
  }

  async function launchQRRound() {
    stopQRPolling();
    const img = $('qr-img');
    const ph = $('qr-placeholder');
    if (img) img.classList.add('hidden');
    if (ph) {
      ph.classList.remove('hidden');
      ph.innerHTML = '<span class="spinner"></span>正在生成二维码…';
    }
    if ($('qr-url')) $('qr-url').textContent = '';
    if ($('qr-message')) $('qr-message').textContent = '正在生成二维码…';
    $('qr-cancel').disabled = false;
    $('qr-login-btn').disabled = true;
    updateQRBatchUI(state.qrBatch.active ? '正在生成二维码' : '');
    try {
      const res = await api('/api/login/qr', { method: 'POST' });
      if (!res.ok || !res.qr) {
        throw new Error((res && res.error) || '生成二维码失败');
      }
      state.qrId = res.qr.id;
      renderQRSnapshot(res.qr);
      if (res.qr.done) return;
      state.qrPolling = true;
      state.qrTimer = setInterval(async () => {
        if (!state.qrPolling || !state.qrId) return;
        try {
          const r = await api('/api/login/qr/' + encodeURIComponent(state.qrId));
          if (r && r.qr) renderQRSnapshot(r.qr);
        } catch (e) {
          stopQRPolling();
          if (state.qrBatch.active) {
            onQRBatchFailure(e.message || '扫码会话已断开');
          } else {
            $('qr-message').textContent = e.message || '扫码会话已断开';
          }
        }
      }, 900);
    } catch (e) {
      const msg = e.message || '生成二维码失败';
      if (state.qrBatch.active) {
        onQRBatchFailure(msg);
      } else {
        $('qr-message').textContent = msg;
        if (ph) ph.textContent = '二维码生成失败';
        toast(msg, true);
      }
    } finally {
      syncControls();
    }
  }

  async function startQRLogin() {
    state.qrBatch.active = false;
    state.qrBatch.waiting = false;
    clearQRBatchTimer();
    openQRModal();
    await launchQRRound();
  }

  async function startBatchQRLogin() {
    const count = Number($('batch-qr-count').value);
    const delaySec = Number($('batch-qr-delay').value);
    if (!Number.isInteger(count) || count < 1 || count > 20) {
      toast('登录数量需为 1–20 的整数', true);
      $('batch-qr-count').focus();
      return;
    }
    if (!Number.isFinite(delaySec) || delaySec < 0 || delaySec > 120) {
      toast('二维码生成延时需为 0–120 秒', true);
      $('batch-qr-delay').focus();
      return;
    }
    closeBatchModal();
    clearQRBatchTimer();
    state.qrBatch = { active: true, total: count, done: 0, failed: 0, delay: Math.round(delaySec * 1000), nextTimer: null, waiting: false };
    openQRModal();
    await launchQRRound();
  }

  async function cancelQRLogin() {
    const id = state.qrId;
    const b = state.qrBatch;
    const wasBatch = b.active;
    const ok = wasBatch ? Math.max(0, b.done - b.failed) : 0;
    const failed = wasBatch ? b.failed : 0;
    if (wasBatch) {
      b.active = false;
      b.waiting = false;
      clearQRBatchTimer();
    }
    stopQRPolling();
    closeQRModal();
    if (id) {
      try { await api('/api/login/qr/' + encodeURIComponent(id) + '/cancel', { method: 'POST' }); } catch (_) { /* ignore */ }
    }
    if (wasBatch) {
      toast(`已取消批量扫码：成功 ${ok} 个，失败 ${failed} 个`);
      refreshStatus(false);
    }
  }

  /* ---------- SMS login ---------- */

  function setSMSMessage(text, type = '') {
    const el = $('sms-message');
    el.textContent = text;
    el.className = 'modal-desc sms-message' + (type ? ' ' + type : '');
  }

  function cleanupSMSCaptcha() {
    if (state.sms.geetestHandler) {
      window.removeEventListener('message', state.sms.geetestHandler);
      state.sms.geetestHandler = null;
    }
    if (state.sms.geetestFrame) {
      try { state.sms.geetestFrame.remove(); } catch (_) { /* ignore */ }
      state.sms.geetestFrame = null;
    }
    const box = $('sms-geetest');
    if (box) box.innerHTML = '';
  }

  function resetSMSToPhoneStep() {
    state.sms.runId++;
    state.sms.captcha = null;
    state.sms.captchaKey = '';
    cleanupSMSCaptcha();
    $('sms-phone').disabled = false;
    $('sms-cid').disabled = false;
    $('sms-geetest').classList.add('hidden');
    $('sms-code-row').classList.add('hidden');
    $('sms-code').disabled = false;
    $('sms-code').value = '';
    $('sms-links').classList.add('hidden');
    $('sms-send-btn').classList.remove('hidden');
    $('sms-send-btn').textContent = '发送验证码';
    $('sms-send-btn').disabled = false;
    $('sms-verify-btn').classList.add('hidden');
    $('sms-verify-btn').disabled = false;
    setSMSMessage('选择国家/地区并输入手机号，完成 B 站官方极验后发送短信验证码。');
  }

  function clearSMSBatchTimer() {
    if (state.smsBatch.timer) {
      clearTimeout(state.smsBatch.timer);
      state.smsBatch.timer = null;
    }
  }

  function updateSMSBatchUI(extra, cls = '') {
    const b = state.smsBatch;
    const box = $('sms-batch-progress');
    if (!b.active) {
      box.classList.add('hidden');
      box.textContent = '';
      $('sms-title').textContent = '短信验证码登录';
      return;
    }
    const ok = Math.max(0, b.done - b.failed);
    const finished = b.done + b.failed;
    $('sms-title').textContent = `短信验证码登录（批量 ${Math.min(finished + 1, b.total)}/${b.total}）`;
    if (!box) return;
    box.classList.remove('hidden');
    box.className = 'batch-progress' + (cls ? ' ' + cls : '');
    const base = `批量进度：已完成 ${finished} / ${b.total}，成功 ${ok}，失败 ${b.failed}`;
    box.textContent = extra ? `${extra} · ${base}` : base;
  }

  function finishSMSBatch() {
    const b = state.smsBatch;
    clearSMSBatchTimer();
    b.active = false;
    b.waiting = false;
    const ok = Math.max(0, b.done - b.failed);
    const failed = b.failed;
    updateSMSBatchUI();
    const box = $('sms-batch-progress');
    box.classList.remove('hidden');
    box.className = 'batch-progress ' + (failed > 0 ? 'error' : 'success');
    box.textContent = `批量短信登录结束：成功 ${ok} 个，失败 ${failed} 个`;
    setSMSMessage(failed > 0 ? `批量短信登录结束：成功 ${ok} 个，失败 ${failed} 个` : `批量短信登录完成：成功登录 ${ok} 个账号`, failed > 0 ? 'error' : 'success');
    $('sms-phone').disabled = true;
    $('sms-cid').disabled = true;
    $('sms-code').disabled = true;
    $('sms-code-row').classList.add('hidden');
    $('sms-links').classList.add('hidden');
    $('sms-send-btn').classList.add('hidden');
    $('sms-verify-btn').classList.add('hidden');
    $('sms-cancel').textContent = '关闭';
    $('sms-cancel').disabled = false;
    toast(failed > 0 ? `批量短信结束：成功 ${ok} 个，失败 ${failed} 个` : `批量短信登录完成：成功 ${ok} 个账号`, failed > 0);
    refreshStatus(false);
  }

  function openSMSModal() {
    $('sms-modal').classList.remove('hidden');
    $('sms-cid').value = '86';
    resetSMSToPhoneStep();
    if (state.smsBatch.active) {
      const b = state.smsBatch;
      $('sms-cancel').textContent = '取消批量';
      updateSMSBatchUI(`第 ${Math.min(b.done + b.failed + 1, b.total)} 个账号`, '');
      setSMSMessage(`批量短信登录：第 ${b.done + b.failed + 1} / ${b.total} 个账号，请输入手机号并完成极验。`);
    } else {
      $('sms-cancel').textContent = '取消';
      updateSMSBatchUI();
    }
    setTimeout(() => $('sms-phone').focus(), 40);
  }

  function handleSMSCancel() {
    const b = state.smsBatch;
    if (b.active) {
      const ok = Math.max(0, b.done - b.failed);
      const failed = b.failed;
      clearSMSBatchTimer();
      b.active = false;
      b.waiting = false;
      closeSMSModal();
      toast(`已取消批量短信登录：成功 ${ok} 个，失败 ${failed} 个`);
      refreshStatus(false);
      return;
    }
    closeSMSModal();
  }

  function startBatchSMSLogin() {
    const count = Number($('batch-sms-count').value);
    const delaySec = Number($('batch-sms-delay').value);
    if (!Number.isInteger(count) || count < 1 || count > 20) {
      toast('登录数量需为 1–20 的整数', true);
      $('batch-sms-count').focus();
      return;
    }
    if (!Number.isFinite(delaySec) || delaySec < 0 || delaySec > 120) {
      toast('账号间隔延时需为 0–120 秒', true);
      $('batch-sms-delay').focus();
      return;
    }
    closeBatchModal();
    clearSMSBatchTimer();
    state.smsBatch = { active: true, total: count, done: 0, failed: 0, delay: Math.round(delaySec * 1000), timer: null, waiting: false };
    openSMSModal();
  }

  function closeSMSModal() {
    state.sms.runId++;
    $('sms-modal').classList.add('hidden');
    $('sms-geetest').innerHTML = '';
    $('sms-phone').disabled = false;
    $('sms-cid').disabled = false;
    $('sms-code').disabled = false;
    $('sms-send-btn').disabled = false;
    $('sms-verify-btn').disabled = false;
    $('sms-cancel').disabled = false;
    syncControls();
  }

  function startSMSCaptcha() {
    const phone = $('sms-phone').value.trim();
    const cid = Number($('sms-cid').value) || 86;
    if (!phone) {
      toast('请输入手机号', true);
      $('sms-phone').focus();
      return;
    }
    if (!/^[0-9+\-\s]{6,20}$/.test(phone)) {
      toast('请输入正确的手机号', true);
      $('sms-phone').focus();
      return;
    }
    const runId = ++state.sms.runId;
    state.sms.phone = phone;
    state.sms.cid = cid;
    state.sms.captcha = null;
    state.sms.captchaKey = '';
    $('sms-send-btn').disabled = true;
    $('sms-verify-btn').classList.add('hidden');
    $('sms-verify-btn').disabled = false;
    $('sms-code-row').classList.add('hidden');
    $('sms-code').disabled = false;
    $('sms-code').value = '';
    $('sms-links').classList.add('hidden');
    $('sms-geetest').innerHTML = '';
    $('sms-geetest').classList.add('hidden');
    setSMSMessage('正在准备人机验证…');
    cleanupSMSCaptcha();
    api('/api/login/sms/captcha', { method: 'POST' }).then((res) => {
      if (runId !== state.sms.runId) return;
      if (!res || !res.ok) throw new Error((res && res.error) || '获取极验参数失败');
      if (!res.token || !res.gt || !res.challenge) throw new Error('极验参数不完整，请重试');
      state.sms.captcha = res;
      $('sms-phone').disabled = true;
      $('sms-cid').disabled = true;
      $('sms-geetest').classList.remove('hidden');
      setSMSMessage('请完成下方 B 站官方极验人机验证，验证通过后会自动发送短信验证码。');
      // Geetest runs inside a sandboxed, opaque-origin iframe. Even if its
      // third-party script is compromised it cannot read the page token or
      // call the local /api endpoints; only the validate result is posted back.
      const frame = document.createElement('iframe');
      frame.className = 'sms-geetest-frame';
      frame.setAttribute('sandbox', 'allow-scripts');
      frame.setAttribute('title', 'B 站官方极验');
      frame.src = '/geetest-frame.html';
      state.sms.geetestFrame = frame;
      const onMessage = (ev) => {
        if (!state.sms.geetestFrame || ev.source !== state.sms.geetestFrame.contentWindow) return;
        const data = ev.data || {};
        if (data.runId !== runId) return;
        if (data.type === 'bilidl-geetest-ready') {
          if (runId === state.sms.runId) setSMSMessage('请点击下方验证按钮开始人机验证。');
        } else if (data.type === 'bilidl-geetest-result') {
          if (runId !== state.sms.runId) return;
          if (!data.validate || !data.seccode) {
            setSMSMessage('验证结果不完整，请重新验证。', 'error');
            return;
          }
          cleanupSMSCaptcha();
          submitSMSSend(runId, { geetest_validate: data.validate, geetest_seccode: data.seccode });
        } else if (data.type === 'bilidl-geetest-error') {
          if (runId !== state.sms.runId) return;
          setSMSMessage(data.message || '极验组件出错，请点击「取消」后重试。', 'error');
          cleanupSMSCaptcha();
          $('sms-geetest').classList.add('hidden');
          $('sms-send-btn').disabled = false;
          $('sms-phone').disabled = false;
          $('sms-cid').disabled = false;
        }
      };
      state.sms.geetestHandler = onMessage;
      window.addEventListener('message', onMessage);
      frame.addEventListener('load', () => {
        if (runId !== state.sms.runId || !state.sms.geetestFrame) return;
        frame.contentWindow.postMessage({
          type: 'bilidl-geetest-start', runId, gt: res.gt, challenge: res.challenge,
        }, '*');
      });
      $('sms-geetest').appendChild(frame);
    }).catch((e) => {
      if (runId !== state.sms.runId) return;
      setSMSMessage(e.message || '获取人机验证失败', 'error');
      cleanupSMSCaptcha();
      $('sms-geetest').classList.add('hidden');
      $('sms-send-btn').disabled = false;
      $('sms-phone').disabled = false;
      $('sms-cid').disabled = false;
      toast(e.message || '获取人机验证失败', true);
    });
  }

  async function submitSMSSend(runId, result) {
    setSMSMessage('人机验证通过，正在发送短信验证码…');
    cleanupSMSCaptcha();
    $('sms-geetest').classList.add('hidden');
    try {
      const res = await api('/api/login/sms/send', {
        method: 'POST',
        body: {
          phone: state.sms.phone,
          cid: state.sms.cid,
          token: state.sms.captcha.token,
          challenge: state.sms.captcha.challenge,
          validate: result.geetest_validate,
          seccode: result.geetest_seccode,
        },
      });
      if (runId !== state.sms.runId) return;
      if (!res || !res.ok) throw new Error((res && res.error) || '发送短信验证码失败');
      state.sms.captchaKey = res.captcha_key;
      $('sms-geetest').innerHTML = '';
      $('sms-geetest').classList.add('hidden');
      setSMSMessage('短信验证码已发送至 ' + state.sms.phone + '（5 分钟内有效），请输入收到的验证码。', 'success');
      $('sms-code-row').classList.remove('hidden');
      $('sms-code').disabled = false;
      $('sms-code').value = '';
      $('sms-links').classList.remove('hidden');
      $('sms-send-btn').classList.add('hidden');
      $('sms-send-btn').disabled = false;
      $('sms-verify-btn').classList.remove('hidden');
      $('sms-verify-btn').disabled = false;
      $('sms-cancel').textContent = '取消';
      setTimeout(() => $('sms-code').focus(), 40);
    } catch (e) {
      if (runId !== state.sms.runId) return;
      setSMSMessage(e.message || '发送短信验证码失败', 'error');
      $('sms-geetest').innerHTML = '';
      $('sms-geetest').classList.add('hidden');
      $('sms-phone').disabled = false;
      $('sms-cid').disabled = false;
      $('sms-send-btn').disabled = false;
      $('sms-send-btn').classList.remove('hidden');
      $('sms-send-btn').textContent = '重新发送';
      toast(e.message || '发送短信验证码失败', true);
    }
  }

  async function submitSMSVerify() {
    const code = $('sms-code').value.trim();
    if (!/^\d{4,8}$/.test(code)) {
      toast('请输入短信验证码', true);
      $('sms-code').focus();
      return;
    }
    const runId = state.sms.runId;
    $('sms-verify-btn').disabled = true;
    $('sms-code').disabled = true;
    setSMSMessage('正在验证短信验证码…');
    try {
      const res = await api('/api/login/sms/verify', {
        method: 'POST',
        body: {
          phone: state.sms.phone,
          cid: state.sms.cid,
          code,
          captcha_key: state.sms.captchaKey,
        },
      });
      if (runId !== state.sms.runId) return;
      if (!res || !res.ok) throw new Error((res && res.error) || '短信登录失败');
      toast('短信登录成功');
      appendLog(res.message || '短信登录成功', { progress: false });
      if (state.smsBatch.active) {
        const b = state.smsBatch;
        b.done++;
        refreshStatus(false);
        if (b.done + b.failed >= b.total) {
          finishSMSBatch();
          return;
        }
        const sec = Math.max(0, Math.round(b.delay / 1000));
        b.waiting = true;
        clearSMSBatchTimer();
        $('sms-phone').disabled = true;
        $('sms-cid').disabled = true;
        $('sms-code').disabled = true;
        $('sms-code-row').classList.add('hidden');
        $('sms-links').classList.add('hidden');
        $('sms-verify-btn').classList.add('hidden');
        $('sms-send-btn').classList.add('hidden');
        $('sms-cancel').disabled = false;
        setSMSMessage(`第 ${b.done} 个账号登录成功，${sec} 秒后进入下一个账号（已完成 ${b.done}/${b.total}）`, 'success');
        updateSMSBatchUI(`第 ${b.done} 个账号成功`, 'success');
        b.timer = setTimeout(() => {
          b.timer = null;
          if (!state.smsBatch.active) return;
          b.waiting = false;
          openSMSModal();
        }, Math.max(0, b.delay));
        return;
      }
      closeSMSModal();
      await refreshStatus(false);
    } catch (e) {
      if (runId !== state.sms.runId) return;
      setSMSMessage(e.message || '短信登录失败', 'error');
      toast(e.message || '短信登录失败', true);
      $('sms-code').disabled = false;
      $('sms-verify-btn').disabled = false;
      $('sms-code').focus();
      $('sms-code').select();
    }
  }

  /* ---------- batch login modal ---------- */

  function setBatchTab(mode) {
    state.batchTab = mode;
    document.querySelectorAll('#batch-tabs .batch-tab').forEach((tab) => {
      tab.classList.toggle('active', tab.dataset.mode === mode);
    });
    ['qr', 'sms', 'cookie'].forEach((m) => {
      const pane = $('batch-' + m + '-pane');
      if (pane) pane.classList.toggle('hidden', m !== mode);
    });
  }

  function openBatchModal() {
    $('batch-modal').classList.remove('hidden');
    setBatchTab(state.batchTab || 'qr');
    renderBatchCookieFiles();
  }

  function closeBatchModal() {
    $('batch-modal').classList.add('hidden');
  }

  function renderBatchCookieFiles() {
    const hint = $('batch-cookie-file-hint');
    const files = state.batchCookieFiles || [];
    if (!files.length) {
      hint.textContent = '未选择文件';
      return;
    }
    const names = files.map((f) => f.name);
    hint.textContent = `已选择 ${files.length} 个文件：${names.slice(0, 3).join('、')}${names.length > 3 ? ' 等' : ''}`;
    hint.title = names.join('\n');
  }

  async function pickBatchCookieFiles() {
    const input = document.createElement('input');
    input.type = 'file';
    input.multiple = true;
    input.accept = '.json,.txt,.cookies,application/json,text/plain';
    input.style.display = 'none';
    document.body.appendChild(input);
    input.addEventListener('change', async () => {
      const picked = Array.from(input.files || []);
      input.remove();
      if (!picked.length) return;
      const loaded = [];
      for (const file of picked) {
        if (file.size > 2 * 1024 * 1024) {
          toast(`文件「${file.name}」超过 2MB，已跳过`, true);
          continue;
        }
        try {
          loaded.push({ name: file.name, text: await file.text() });
        } catch (_) {
          toast(`读取文件「${file.name}」失败`, true);
        }
      }
      if (loaded.length) {
        state.batchCookieFiles = loaded;
        renderBatchCookieFiles();
      }
    });
    input.click();
  }

  async function startBatchCookieImport() {
    const parts = [];
    const text = $('batch-cookie-text').value.trim();
    if (text) parts.push(text);
    (state.batchCookieFiles || []).forEach((f) => {
      if (f.text && f.text.trim()) parts.push(f.text.trim());
    });
    if (!parts.length) {
      toast('请粘贴 Cookie 内容或选择 Cookie 文件', true);
      $('batch-cookie-text').focus();
      return;
    }
    const combined = parts.join('\n\n---\n\n');
    if (combined.length > 2 * 1024 * 1024) {
      toast('Cookie 内容总大小超过 2MB，请分批导入', true);
      return;
    }
    const btn = $('batch-cookie-start');
    const box = $('batch-cookie-progress');
    btn.disabled = true;
    btn.textContent = '正在导入…';
    box.classList.remove('hidden');
    box.className = 'batch-progress';
    box.textContent = '正在逐个账号导入 Cookie，请不要关闭程序…';
    const result = await requestCookieLogin(combined, '批量 Cookie');
    btn.disabled = false;
    btn.textContent = '开始批量导入';
    const res = result.res || {};
    const total = Number(res.total) || 0;
    const success = Number(res.success_count) || 0;
    const failed = Number(res.failed_count) || 0;
    if (!total) {
      box.className = 'batch-progress error';
      box.textContent = result.error || 'Cookie 导入失败';
      toast(result.error || 'Cookie 导入失败', true);
      return;
    }
    let details = failed > 0 && Array.isArray(res.results)
      ? res.results.filter((x) => !x.ok).slice(0, 5).map((x) => `#${x.index}：${x.error || '登录失败'}`).join('；')
      : '';
    box.className = 'batch-progress ' + (failed > 0 ? 'error' : 'success');
    box.textContent = `批量导入结束：共 ${total} 个，成功 ${success} 个，失败 ${failed} 个${details ? '。失败原因：' + details : ''}`;
    toast(failed > 0 ? `Cookie 批量导入：成功 ${success} 个，失败 ${failed} 个` : `Cookie 批量导入完成：成功 ${success} 个账号`, failed > 0);
    if (success > 0) {
      await refreshStatus(false);
      if (failed === 0) {
        $('batch-cookie-text').value = '';
        state.batchCookieFiles = [];
        renderBatchCookieFiles();
      }
    }
  }

  /* ---------- clipboard watcher ---------- */

  function clipboardWatchEnabled() {
    return !(state.settings && state.settings.general && state.settings.general.clipboard_watch === false);
  }

  function updateClipboardToggle() {
    const btn = $('clipboard-toggle-btn');
    if (!btn) return;
    const on = clipboardWatchEnabled() && !state.clipboard.unavailable;
    btn.textContent = state.clipboard.unavailable ? '剪贴板监听：不可用' : ('剪贴板监听：' + (clipboardWatchEnabled() ? '开' : '关'));
    btn.title = state.clipboard.unavailable ? '当前系统或环境不支持读取剪贴板' : '点击开启/关闭剪贴板监听';
  }

  function clearClipboardCandidate() {
    state.clipboard.pending = [];
    if ($('clipboard-bar')) $('clipboard-bar').classList.add('hidden');
  }

  function renderClipboardBar() {
    const bar = $('clipboard-bar');
    const pending = state.clipboard.pending || [];
    if (!clipboardWatchEnabled() || !pending.length) {
      bar.classList.add('hidden');
      return;
    }
    const preview = pending.slice(0, 3).join('  ');
    $('clipboard-preview').textContent = pending.length > 3 ? `${preview} 等 ${pending.length} 个` : preview;
    bar.classList.remove('hidden');
  }

  function fillClipboardTargets() {
    const pending = state.clipboard.pending || [];
    if (!pending.length) return;
    const current = $('targets').value.trim();
    const existing = new Set(getTargets());
    const fresh = pending.filter((x) => !existing.has(x));
    if (!fresh.length) {
      toast('输入框中已包含剪贴板里的链接');
      state.clipboard.dismissed = state.clipboard.lastText;
      clearClipboardCandidate();
      return;
    }
    $('targets').value = current ? current + '\n' + fresh.join('\n') : fresh.join('\n');
    onTargetEdited();
    state.clipboard.dismissed = state.clipboard.lastText;
    clearClipboardCandidate();
    toast(`已填入 ${fresh.length} 个 B 站链接`);
  }

  function stopClipboardWatch() {
    if (state.clipboard.timer) {
      clearInterval(state.clipboard.timer);
      state.clipboard.timer = null;
    }
  }

  async function pollClipboardOnce() {
    if (!clipboardWatchEnabled() || state.clipboard.unavailable) return;
    if (document.hidden || state.clipboard.polling) return;
    state.clipboard.polling = true;
    try {
      const res = await api('/api/clipboard');
      if (!res || !res.ok) {
        const msg = (res && res.error) || '';
        // Only permanently disable when the platform/tool cannot read the
        // clipboard at all; transient lock errors should retry next tick.
        if (msg && /不支持/.test(msg)) {
          state.clipboard.unavailable = true;
          updateClipboardToggle();
          stopClipboardWatch();
        }
        return;
      }
      const text = String(res.text || '');
      const targets = Array.isArray(res.targets) ? res.targets : [];
      if (text === state.clipboard.lastText) return;
      state.clipboard.lastText = text;
      if (!targets.length || text === state.clipboard.dismissed) {
        clearClipboardCandidate();
        return;
      }
      const currentValues = new Set(getTargets());
      if (targets.every((x) => currentValues.has(x))) {
        clearClipboardCandidate();
        return;
      }
      state.clipboard.pending = targets;
      renderClipboardBar();
    } catch (_) {
      /* transient API error — try again on the next tick */
    } finally {
      state.clipboard.polling = false;
    }
  }

  function syncClipboardWatch() {
    const enabled = clipboardWatchEnabled() && !state.clipboard.unavailable;
    updateClipboardToggle();
    if (!enabled) {
      stopClipboardWatch();
      clearClipboardCandidate();
      return;
    }
    if (!state.clipboard.timer) {
      state.clipboard.timer = setInterval(pollClipboardOnce, 1200);
    }
    pollClipboardOnce();
  }

  async function toggleClipboardWatch() {
    if (state.clipboard.unavailable) {
      toast('当前系统或环境不支持读取剪贴板', true);
      return;
    }
    if (!state.settings) return;
    const draft = cloneJSON(state.settings);
    if (!draft.general) draft.general = {};
    const next = !clipboardWatchEnabled();
    draft.general.clipboard_watch = next;
    const ok = await persistSettingsDraft(draft, { toast: next ? '已开启剪贴板监听' : '已关闭剪贴板监听' });
    if (ok) {
      state.clipboard.lastText = '';
      state.clipboard.dismissed = '';
      state.clipboard.pending = [];
      syncClipboardWatch();
    }
  }

  /* ---------- subscriptions ---------- */

  function fmtSubTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return d.toLocaleString('zh-CN', { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
  }

  function renderSubscriptions() {
    const items = state.subs || [];
    $('subs-count').textContent = String(items.length);
    const navSubs = $('nav-subs-count');
    if (navSubs) {
      navSubs.textContent = items.length > 99 ? '99+' : String(items.length);
      navSubs.classList.toggle('hidden', items.length === 0);
    }
    const subPageHint = $('subs-page-hint');
    if (subPageHint) {
      const enabledCount = items.filter((sub) => sub.enabled).length;
      subPageHint.textContent = items.length ? `共 ${items.length} 条 · 启用 ${enabledCount} 条` : '暂无订阅';
    }
    $('sub-empty').classList.toggle('hidden', items.length > 0);
    if (!items.length) {
      $('sub-items').innerHTML = '';
      return;
    }
    $('sub-items').innerHTML = items.map((sub) => {
      const checking = Boolean(sub.checking || state.subCheckBusy.has(sub.id));
      const kind = sub.kind || '订阅';
      const last = fmtSubTime(sub.last_checked);
      const status = sub.last_status || (sub.enabled ? '等待自动检查' : '已暂停自动检查');
      const statusCls = sub.last_error ? 'sub-status error' : 'sub-status';
      const statusTitle = sub.last_error ? ` title="${escHTML(sub.last_error)}"` : '';
      const meta = [];
      if (last) meta.push('上次检查 ' + last);
      if (Number(sub.seen_count) > 0) meta.push(`已记录 ${sub.seen_count} 个视频`);
      if (Number(sub.last_new_count) > 0) meta.push(`上次新增 ${sub.last_new_count} 个`);
      return `<div class="sub-item ${sub.enabled ? '' : 'disabled'}" data-sub-id="${escHTML(sub.id)}">
        <div class="sub-main">
          <div class="sub-title-row">
            <span class="sub-title">${escHTML(sub.title || sub.target)}</span>
            <span class="badge badge-soft">${escHTML(kind)}</span>
            ${checking ? '<span class="badge badge-blue"><i class="dot"></i><span>检查中…</span></span>' : ''}
          </div>
          <div class="sub-target" title="${escHTML(sub.target)}">${escHTML(sub.target)}</div>
          <div class="${statusCls}"${statusTitle}>${escHTML(status)}${meta.length ? ' · ' + escHTML(meta.join(' · ')) : ''}</div>
        </div>
        <div class="sub-actions">
          <label class="sub-toggle" title="自动定时检查"><input type="checkbox" data-sub-action="toggle" ${sub.enabled ? 'checked' : ''}>自动</label>
          <input class="sub-interval-input" type="number" min="1" max="10080" value="${Number(sub.interval_min) || 30}" title="检查间隔（分钟）" data-sub-action="interval">
          <button class="btn btn-small" type="button" data-sub-action="check" ${checking ? 'disabled' : ''}>${checking ? '检查中…' : '立即检查'}</button>
          <button class="btn btn-small" type="button" data-sub-action="delete">删除</button>
        </div>
      </div>`;
    }).join('');
  }

  async function loadSubscriptions(silent = true) {
    try {
      const res = await api('/api/subscriptions');
      state.subs = res.subscriptions || [];
      renderSubscriptions();
    } catch (e) {
      if (!silent) toast(e.message || '读取订阅失败', true);
    }
  }

  async function addSubscription() {
    if (state.subAddBusy) return;
    const target = $('sub-target').value.trim();
    const interval = Number($('sub-interval').value);
    if (!target) {
      toast('请输入 UP 主空间、收藏夹或合集链接', true);
      $('sub-target').focus();
      return;
    }
    if (!Number.isInteger(interval) || interval < 1 || interval > 10080) {
      toast('检查间隔需为 1–10080 分钟的整数', true);
      $('sub-interval').focus();
      return;
    }
    state.subAddBusy = true;
    const btn = $('sub-add-btn');
    btn.disabled = true;
    btn.textContent = '正在解析…';
    try {
      const res = await api('/api/subscriptions', { method: 'POST', body: { target, interval_min: interval } });
      if (res.ok) {
        state.subs = res.subscriptions || state.subs;
        $('sub-target').value = '';
        const sub = res.subscription || {};
        toast(`已添加订阅「${sub.title || target}」，已记录 ${sub.seen_count || 0} 个现有视频，之后的新视频会自动下载`);
      } else {
        toast(res.error || '添加订阅失败', true);
      }
    } catch (e) {
      toast(e.message || '添加订阅失败', true);
    } finally {
      state.subAddBusy = false;
      btn.disabled = false;
      btn.textContent = '添加订阅';
      renderSubscriptions();
    }
  }

  async function checkSubscription(id) {
    if (!id || state.subCheckBusy.has(id)) return;
    state.subCheckBusy.add(id);
    renderSubscriptions();
    try {
      const res = await api('/api/subscription/check', { method: 'POST', body: { id } });
      if (Array.isArray(res.subscriptions)) state.subs = res.subscriptions;
      if (!res.ok) {
        toast(res.error || '检查订阅失败', true);
      } else {
        const sub = res.subscription || {};
        if (Number(sub.last_new_count) > 0) {
          toast(`发现 ${sub.last_new_count} 个新视频，已加入下载队列`);
          await refreshJobs().catch(() => {});
        } else if (sub.last_error) {
          toast('检查完成，但有新视频加入下载队列失败', true);
        } else {
          toast('检查完成，没有新视频');
        }
      }
    } catch (e) {
      toast(e.message || '检查订阅失败', true);
    } finally {
      state.subCheckBusy.delete(id);
      renderSubscriptions();
    }
  }

  async function deleteSubscription(id) {
    const sub = (state.subs || []).find((x) => x.id === id);
    if (!sub) return;
    if (!confirm(`确定删除订阅「${sub.title || sub.target}」？\n已下载的视频不受影响。`)) return;
    try {
      const res = await api('/api/subscription/delete', { method: 'POST', body: { id } });
      if (res.ok) {
        state.subs = res.subscriptions || (state.subs || []).filter((x) => x.id !== id);
        toast('已删除订阅');
      } else {
        toast(res.error || '删除订阅失败', true);
      }
    } catch (e) {
      toast(e.message || '删除订阅失败', true);
    }
    renderSubscriptions();
  }

  async function updateSubscription(id, patch, okMessage) {
    try {
      const res = await api('/api/subscription/update', { method: 'POST', body: Object.assign({ id }, patch) });
      if (Array.isArray(res.subscriptions)) state.subs = res.subscriptions;
      if (!res.ok) toast(res.error || '更新订阅失败', true);
      else if (okMessage) toast(okMessage);
    } catch (e) {
      toast(e.message || '更新订阅失败', true);
    }
    renderSubscriptions();
  }

  /* ---------- misc UI ---------- */

  function syncControls() {
    const live = isLiveMode();
    const videoEl = $('video');

    // Entering live mode forces "video" on and remembers the previous choice;
    // leaving live mode restores it so "only audio" preferences are not lost.
    if (live !== state.liveMode) {
      if (live) {
        state.preLiveVideo = videoEl.checked;
      } else if (typeof state.preLiveVideo === 'boolean') {
        videoEl.checked = state.preLiveVideo;
        state.preLiveVideo = null;
      }
      state.liveMode = live;
    }
    if (live) videoEl.checked = true;

    const video = videoEl.checked;
    const audioOnly = !live && !video;
    const active = activeRunningJob();
    const running = Boolean(active);
    const stopRequested = Boolean(active && active.stop_requested);
    const starting = Boolean(state.starting);
    const busyJobs = hasBusyJobs();
    const hasTarget = getTargets().length > 0;
    const busy = state.queryBusy || starting || busyJobs;

    // Query / job actions (new downloads are queued while another task is running)
    $('info-btn').disabled = state.queryBusy || starting || !hasTarget;
    $('formats-btn').disabled = state.queryBusy || starting || !hasTarget;
    $('download-btn').disabled = state.queryBusy || starting || !hasTarget || (audioOnly && $('audio').value === 'none');
    $('download-btn-label').textContent = busyJobs ? '加入队列' : '开始下载';
    $('download-btn').title = busyJobs ? '当前有任务正在进行，点击后加入下载队列' : '';
    $('stop-btn').disabled = !running;
    const stopLabel = $('stop-btn-label');
    if (stopLabel) stopLabel.textContent = stopRequested ? '强制停止' : '停止';
    $('clear-target-btn').disabled = !$('targets').value;

    // Video / audio-only mode
    videoEl.disabled = live;
    videoEl.title = live ? '直播录制固定包含视频，不支持仅音频' : '默认勾选；取消勾选后不下载视频，仅提取音频';
    videoEl.parentElement.title = videoEl.title;

    // Quality / codec only affect video
    $('quality').disabled = audioOnly;
    $('codec').disabled = audioOnly;
    $('quality').title = audioOnly ? '仅音频模式下无需选择画质' : '';
    $('codec').title = audioOnly ? '仅音频模式下无需选择编码' : '';
    document.querySelectorAll('#quality-chips .q-chip').forEach((b) => { b.disabled = audioOnly; });

    // Audio track
    $('audio').disabled = live;
    $('audio').title = live ? '直播录制不支持单独选择音轨' : '';
    const noneOpt = $('audio').querySelector('option[value="none"]');
    if (noneOpt) noneOpt.disabled = audioOnly;
    if ((live || audioOnly) && $('audio').value === 'none') $('audio').value = 'auto';

    // Subtitles / embedded subtitles / danmaku
    const subtitleDisabled = live;
    const embedDisabled = live || audioOnly;
    const danmakuDisabled = live || audioOnly;
    $('subtitle').disabled = subtitleDisabled;
    $('embed-subtitle').disabled = embedDisabled;
    $('danmaku').disabled = danmakuDisabled;
    $('subtitle').parentElement.title = live ? '直播不支持下载字幕' : '下载匹配字幕并保存为 SRT / JSON';
    $('embed-subtitle').parentElement.title = live
      ? '直播不支持内嵌字幕'
      : (audioOnly ? '不下载视频时无法内嵌字幕' : '自动获取字幕并内嵌到视频，同时保存 SRT');
    $('danmaku').parentElement.title = live
      ? '直播不支持弹幕'
      : (audioOnly ? '不下载视频时不下载弹幕' : '下载弹幕 XML');
    const subEnabled = !live && ($('subtitle').checked || (!audioOnly && $('embed-subtitle').checked));
    $('sub-lang').disabled = !subEnabled;
    $('sub-lang').title = subEnabled ? '' : (live ? '直播不支持字幕' : '勾选下载字幕或内嵌字幕后可用');

    // Playlist / extras
    $('all').disabled = live;
    const all = !live && $('all').checked;
    $('part').disabled = live || all;
    $('part').title = live ? '直播不支持选集' : (all ? '已勾选全部 P / 全集，无需填写' : '');
    $('include-extras').disabled = live || !all;
    $('include-extras').parentElement.title = live
      ? '直播不支持花絮 / PV'
      : (!all ? '需先勾选「全部 P / 全集」' : '同时下载花絮 / PV / 预告');

    // Live-only options
    $('duration').disabled = !live;
    $('live-format').disabled = !live;
    $('wait-live').disabled = !live;
    $('duration').title = live ? '留空或 0 表示录到手动停止' : '仅直播录制有效';
    $('live-format').title = live ? '直播录制临时格式，结束后封装为 mp4' : '仅直播录制有效';
    $('wait-live').parentElement.title = live ? '未开播时等待主播开播' : '仅直播录制有效';

    // Account mutation buttons must not run concurrently with a job or query
    ['qr-login-btn', 'sms-login-btn', 'batch-login-btn', 'cookie-login-btn', 'paste-cookie-btn', 'refresh-cookie-btn', 'logout-btn'].forEach((id) => {
      $(id).disabled = busy;
    });
    $('refresh-btn').disabled = state.queryBusy || starting;

    updateTargetHint();
    updateQualityHint();
    syncEpisodeSelection();
  }

  function onFormChange() {
    syncControls();
    syncEpisodeSelection();
    updateTaskModified();
    updatePreview();
  }

  function setLogTab(tab) {
    state.logTab = tab;
    document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t.dataset.tab === tab));
    $('log-panel').classList.toggle('hidden', tab !== 'log');
    $('cmd-panel').classList.toggle('hidden', tab !== 'cmd');
    $('clear-log-btn').classList.toggle('hidden', tab !== 'log');
    if (tab === 'cmd') updatePreview();
  }

  function initTheme() {
    applyThemePreference();
    if (window.matchMedia) {
      const mq = window.matchMedia('(prefers-color-scheme: dark)');
      const onChange = () => { if (state.settings && state.settings.general && state.settings.general.theme === 'system') applyThemePreference(); };
      if (mq.addEventListener) mq.addEventListener('change', onChange);
      else if (mq.addListener) mq.addListener(onChange);
    }
    $('theme-toggle').addEventListener('click', async () => {
      const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
      document.documentElement.dataset.theme = next;
      try { localStorage.setItem('bilidl-theme', next); } catch (_) { /* ignore */ }
      if (state.settings) {
        const draft = cloneJSON(state.settings);
        setPath(draft, 'general.theme', next);
        await persistSettingsDraft(draft, { toast: next === 'dark' ? '已切换到深色主题' : '已切换到浅色主题' });
      }
    });
  }

  const VIEW_META = {
    download: { title: '下载', sub: '粘贴 B 站链接或分享文案，选择清晰度并开始下载' },
    jobs: { title: '下载列表', sub: '查看任务队列、下载进度、输出目录与实时运行日志' },
    subs: { title: '定时订阅', sub: '定时检查 UP 主投稿、收藏夹与合集，发现新视频自动入队' },
    accounts: { title: '账号', sub: '登录 B 站账号、管理账号池与 Cookie 自动续期' },
  };
  const VIEW_NAMES = Object.keys(VIEW_META);

  function viewFromHash() {
    const raw = (window.location.hash || '').replace(/^#\/?/, '');
    return VIEW_NAMES.includes(raw) ? raw : 'download';
  }

  function switchView(view, opts = {}) {
    if (!VIEW_NAMES.includes(view)) view = 'download';
    const changed = state.view !== view;
    state.view = view;
    document.querySelectorAll('[data-nav]').forEach((btn) => {
      const active = btn.dataset.nav === view;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-current', active ? 'page' : 'false');
    });
    document.querySelectorAll('[data-view-panel]').forEach((panel) => {
      panel.classList.toggle('hidden', panel.dataset.viewPanel !== view);
    });
    const meta = VIEW_META[view];
    $('page-title').textContent = meta.title;
    $('page-sub').textContent = meta.sub;
    document.title = meta.title + ' · bilidl 下载器';
    if (!opts.skipHistory) {
      try { window.history.replaceState(null, '', '#' + view); } catch (_) { /* ignore */ }
    }
    if (changed && !opts.initial) window.scrollTo(0, 0);
    if (!opts.initial) {
      if (view === 'subs') loadSubscriptions(true);
      else if (view === 'accounts') refreshStatus(false);
      else if (view === 'jobs') refreshJobs();
    }
  }

  function renderLiveResidueModal() {
    const items = state.liveResidues;
    const busy = state.liveResidueBusy;
    const selected = state.liveResidueSelected;
    $('live-residue-list').innerHTML = items.map((item) => {
      const checked = selected.has(item.id);
      const sizeText = fmtBytes(item.size);
      const segText = item.segments > 1 ? `${item.segments} 个分段` : '单文件';
      const outputs = (item.outputs || []).join('、');
      const files = (item.files || []).join('、');
      return `
        <div class="residue-item">
          <input type="checkbox" data-residue-id="${escHTML(item.id)}" ${checked ? 'checked' : ''} ${busy ? 'disabled' : ''}>
          <div class="residue-info">
            <div class="residue-title"><strong>${escHTML(item.name)}</strong><span class="residue-meta">${sizeText} · ${segText}</span></div>
            <div class="residue-files">临时文件：${escHTML(files)}</div>
            <div class="residue-out" title="${escHTML(item.root)}">封装到：${escHTML(item.root)} / ${escHTML(outputs)}</div>
          </div>
          <button class="link-btn residue-dir-btn" type="button" data-residue-dir="${escHTML(item.dir)}" ${busy ? 'disabled' : ''}>打开目录</button>
        </div>`;
    }).join('');
    let total = 0;
    for (const item of items) {
      if (selected.has(item.id)) total += item.size || 0;
    }
    const all = $('live-residue-all');
    all.checked = items.length > 0 && selected.size === items.length;
    all.indeterminate = selected.size > 0 && selected.size < items.length;
    all.disabled = busy || items.length === 0;
    $('live-residue-summary').textContent = `已选 ${selected.size} / ${items.length} 项，共 ${fmtBytes(total)}`;
    const err = $('live-residue-error');
    if (state.liveResidueError) {
      err.textContent = state.liveResidueError;
      err.classList.remove('hidden');
    } else {
      err.textContent = '';
      err.classList.add('hidden');
    }
    $('live-residue-convert').disabled = busy || selected.size === 0;
    $('live-residue-delete').disabled = busy || selected.size === 0;
    $('live-residue-convert').textContent = busy ? '正在封装…' : '封装为 MP4';
    $('live-residue-later').disabled = busy;
    $('live-residue-close').disabled = busy;
  }

  function openLiveResidueModal(items) {
    state.liveResidues = items || [];
    state.liveResidueSelected = new Set(state.liveResidues.map((it) => it.id));
    state.liveResidueBusy = false;
    state.liveResidueError = '';
    renderLiveResidueModal();
    $('live-residue-modal').classList.remove('hidden');
  }

  function closeLiveResidueModal() {
    if (state.liveResidueBusy) return;
    $('live-residue-modal').classList.add('hidden');
  }

  async function actOnLiveResidues(kind) {
    if (state.liveResidueBusy) return;
    const ids = [...state.liveResidueSelected];
    if (!ids.length) return;
    if (kind === 'delete' && !confirm(`确定清理选中的 ${ids.length} 个临时直播录制目录吗？删除后无法恢复。`)) return;
    state.liveResidueBusy = true;
    state.liveResidueError = '';
    renderLiveResidueModal();
    try {
      let res = await api(`/api/live-residues/${kind}`, { method: 'POST', body: { ids } });
      // Live remux can take minutes; the server runs it in the background and
      // returns 202 with pending=true. Poll status instead of holding the HTTP
      // request (and UI event loop) open for the whole conversion.
      while (kind === 'convert' && res && (res.pending || res.busy)) {
        await new Promise((resolve) => setTimeout(resolve, 800));
        res = await api('/api/live-residues/status');
        if (res.items) {
          state.liveResidues = res.items;
        }
        if (res.busy) {
          $('live-residue-summary').textContent = `正在封装 ${ids.length} 个直播录制文件，请稍候…`;
        } else {
          break;
        }
      }
      const results = res.results || [];
      const fails = results.filter((r) => !r.ok);
      const okCount = results.length - fails.length;
      state.liveResidues = res.items || [];
      state.liveResidueSelected = new Set(state.liveResidues.map((it) => it.id));
      state.liveResidueBusy = false;
      if (fails.length) {
        state.liveResidueError = fails.map((r) => `${r.name}：${r.error || '操作失败'}`).join('；');
      }
      if (kind === 'convert') {
        if (okCount > 0) toast(`已封装 ${okCount} 个直播录制文件到原输出目录`);
      } else if (okCount > 0) {
        toast(`已清理 ${okCount} 个临时录制目录`);
      }
      if (!state.liveResidues.length) {
        $('live-residue-modal').classList.add('hidden');
      } else {
        renderLiveResidueModal();
      }
    } catch (e) {
      state.liveResidueBusy = false;
      state.liveResidueError = e.message || '操作失败';
      renderLiveResidueModal();
    }
  }

  function bindEvents() {
    $('announcement-close').addEventListener('click', closeAnnouncementModal);
    $('announcement-close-btn').addEventListener('click', closeAnnouncementModal);
    $('announcement-dismiss-btn').addEventListener('click', dismissAnnouncementUntilNew);
    $('announcement-modal').addEventListener('click', (e) => {
      if (e.target === $('announcement-modal')) closeAnnouncementModal();
    });
    $('update-close').addEventListener('click', closeUpdateModal);
    $('update-cancel-btn').addEventListener('click', closeUpdateModal);
    $('update-go-btn').addEventListener('click', goToUpdateAction);
    $('update-modal').addEventListener('click', (e) => {
      if (e.target === $('update-modal')) closeUpdateModal();
    });
    $('live-residue-close').addEventListener('click', closeLiveResidueModal);
    $('live-residue-later').addEventListener('click', closeLiveResidueModal);
    $('live-residue-convert').addEventListener('click', () => actOnLiveResidues('convert'));
    $('live-residue-delete').addEventListener('click', () => actOnLiveResidues('delete'));
    $('live-residue-all').addEventListener('change', (e) => {
      if (e.target.checked) state.liveResidueSelected = new Set(state.liveResidues.map((it) => it.id));
      else state.liveResidueSelected = new Set();
      renderLiveResidueModal();
    });
    $('live-residue-list').addEventListener('change', (e) => {
      const id = e.target && e.target.dataset ? e.target.dataset.residueId : '';
      if (!id) return;
      if (e.target.checked) state.liveResidueSelected.add(id);
      else state.liveResidueSelected.delete(id);
      renderLiveResidueModal();
    });
    $('live-residue-list').addEventListener('click', (e) => {
      const btn = e.target && e.target.closest ? e.target.closest('[data-residue-dir]') : null;
      if (!btn) return;
      e.preventDefault();
      const dir = btn.dataset.residueDir;
      api('/api/open', { method: 'POST', body: { path: dir } }).catch((err) => toast(err.message || '无法打开目录', true));
    });
    $('info-btn').addEventListener('click', () => queryData('info'));
    $('formats-btn').addEventListener('click', () => queryData('formats'));
    $('episodes-select-all').addEventListener('click', () => {
      if (!episodeItems().length) return;
      $('all').checked = true;
      syncControls();
      syncEpisodeSelection();
      updatePreview();
    });
    $('episodes-clear').addEventListener('click', () => {
      $('all').checked = false;
      $('part').value = '';
      syncControls();
      syncEpisodeSelection();
      updatePreview();
    });
    $('download-btn').addEventListener('click', startDownload);
    $('stop-btn').addEventListener('click', stopDownload);
    $('clear-finished-btn').addEventListener('click', clearFinishedJobs);
    document.querySelectorAll('[data-nav]').forEach((btn) => {
      btn.addEventListener('click', () => switchView(btn.dataset.nav));
    });
    $('open-jobs-btn').addEventListener('click', () => switchView('jobs'));
    $('top-account-btn').addEventListener('click', () => switchView('accounts'));
    window.addEventListener('hashchange', () => {
      const next = viewFromHash();
      if (next !== state.view) switchView(next, { skipHistory: true });
    });

    $('targets').addEventListener('input', onTargetEdited);
    $('quality').addEventListener('change', () => { syncQualityChips(); updateTaskModified(); updatePreview(); });
    ['codec', 'audio', 'part', 'output', 'sub-lang', 'jobs', 'retries', 'duration', 'live-format', 'container', 'audio-format', 'danmaku-format'].forEach((id) => {
      $(id).addEventListener('input', onFormChange);
      $(id).addEventListener('change', onFormChange);
    });
    ['video', 'all', 'include-extras', 'subtitle', 'embed-subtitle', 'cover', 'danmaku', 'save-info', 'overwrite', 'keep-temp', 'wait-live'].forEach((id) => {
      $(id).addEventListener('change', onFormChange);
    });

    $('task-reset-btn').addEventListener('click', () => {
      applySettingsDefaultsToForm(true);
      toast('下载卡片已恢复为设置中的默认值');
    });
    $('settings-btn').addEventListener('click', openSettingsModal);
    $('settings-close').addEventListener('click', closeSettingsModal);
    $('settings-done').addEventListener('click', closeSettingsModal);
    $('settings-reset-all').addEventListener('click', resetAllSettings);
    $('settings-diagnostics').addEventListener('click', exportDiagnostics);
    $('settings-modal').addEventListener('click', (e) => {
      if (e.target === $('settings-modal')) closeSettingsModal();
    });

    $('paste-btn').addEventListener('click', async () => {
      try {
        const text = await navigator.clipboard.readText();
        if (!text || !text.trim()) { toast('剪贴板为空', true); return; }
        $('targets').value = text.trim();
        onTargetEdited();
        toast('已粘贴剪贴板内容');
      } catch (_) {
        toast('无法读取剪贴板，请直接按 Ctrl+V 粘贴', true);
      }
    });
    $('clear-target-btn').addEventListener('click', () => {
      $('targets').value = '';
      resetPerTarget();
      onTargetEdited();
    });
    $('clipboard-toggle-btn').addEventListener('click', toggleClipboardWatch);
    $('clipboard-fill-btn').addEventListener('click', fillClipboardTargets);
    $('clipboard-dismiss-btn').addEventListener('click', () => {
      state.clipboard.dismissed = state.clipboard.lastText;
      clearClipboardCandidate();
    });

    $('sub-add-btn').addEventListener('click', addSubscription);
    $('sub-target').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') { e.preventDefault(); addSubscription(); }
    });
    $('sub-items').addEventListener('click', (e) => {
      const btn = e.target && e.target.closest ? e.target.closest('[data-sub-action]') : null;
      if (!btn) return;
      const row = btn.closest('.sub-item');
      const id = row && row.dataset ? row.dataset.subId : '';
      const action = btn.dataset.subAction;
      if (!id || btn.tagName === 'INPUT') return;
      if (action === 'check') checkSubscription(id);
      else if (action === 'delete') deleteSubscription(id);
    });
    $('sub-items').addEventListener('change', (e) => {
      const target = e.target;
      if (!target || !target.dataset || !target.dataset.subAction) return;
      const row = target.closest('.sub-item');
      const id = row && row.dataset ? row.dataset.subId : '';
      if (!id) return;
      if (target.dataset.subAction === 'toggle') {
        updateSubscription(id, { enabled: target.checked }, target.checked ? '已开启自动检查' : '已暂停自动检查');
      } else if (target.dataset.subAction === 'interval') {
        const val = Number(target.value);
        if (!Number.isInteger(val) || val < 1 || val > 10080) {
          toast('检查间隔需为 1–10080 分钟的整数', true);
          renderSubscriptions();
          return;
        }
        updateSubscription(id, { interval_min: val }, `检查间隔已改为每 ${val} 分钟`);
      }
    });

    $('open-dir-btn').addEventListener('click', async () => {
      const path = $('output').value || (state.boot && state.boot.default_output) || '';
      try {
        const res = await api('/api/open', { method: 'POST', body: { path } });
        if (res.ok) toast('已打开输出目录');
        else toast(res.error || '打开目录失败', true);
      } catch (e) { toast(e.message || '打开目录失败', true); }
    });
    $('reset-dir-btn').addEventListener('click', () => {
      if (state.boot && state.boot.default_output) {
        $('output').value = state.boot.default_output;
        updatePreview();
        toast('已恢复默认输出目录');
      }
    });

    document.querySelectorAll('.tab').forEach((tab) => tab.addEventListener('click', () => setLogTab(tab.dataset.tab)));
    $('copy-log-btn').addEventListener('click', async () => {
      const text = state.logTab === 'cmd' ? (state.previewCopy || '') : $('log-panel').textContent;
      try {
        await navigator.clipboard.writeText(text || '');
        toast('已复制');
      } catch (_) {
        const ta = document.createElement('textarea');
        ta.value = text || '';
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand('copy'); toast('已复制'); } catch (__) { toast('复制失败', true); }
        ta.remove();
      }
    });
    $('clear-log-btn').addEventListener('click', () => {
      $('log-panel').textContent = '';
      toast('日志已清空');
    });

    $('qr-login-btn').addEventListener('click', startQRLogin);
    $('qr-close').addEventListener('click', cancelQRLogin);
    $('qr-cancel').addEventListener('click', cancelQRLogin);

    $('sms-login-btn').addEventListener('click', () => {
      if (state.smsBatch.active) return;
      openSMSModal();
    });
    $('sms-close').addEventListener('click', handleSMSCancel);
    $('sms-cancel').addEventListener('click', handleSMSCancel);

    $('batch-login-btn').addEventListener('click', openBatchModal);
    $('batch-close').addEventListener('click', closeBatchModal);
    $('batch-qr-cancel').addEventListener('click', closeBatchModal);
    $('batch-sms-cancel').addEventListener('click', closeBatchModal);
    $('batch-cookie-cancel').addEventListener('click', closeBatchModal);
    $('batch-modal').addEventListener('click', (e) => {
      if (e.target === $('batch-modal')) closeBatchModal();
    });
    document.querySelectorAll('#batch-tabs .batch-tab').forEach((tab) => {
      tab.addEventListener('click', () => setBatchTab(tab.dataset.mode));
    });
    $('batch-qr-start').addEventListener('click', startBatchQRLogin);
    $('batch-sms-start').addEventListener('click', startBatchSMSLogin);
    $('batch-cookie-file-btn').addEventListener('click', pickBatchCookieFiles);
    $('batch-cookie-start').addEventListener('click', startBatchCookieImport);
    $('sms-send-btn').addEventListener('click', startSMSCaptcha);
    $('sms-resend-btn').addEventListener('click', startSMSCaptcha);
    $('sms-change-phone-btn').addEventListener('click', resetSMSToPhoneStep);
    $('sms-verify-btn').addEventListener('click', submitSMSVerify);
    $('sms-code').addEventListener('input', () => {
      $('sms-code').value = $('sms-code').value.replace(/\D/g, '').slice(0, 6);
    });
    $('sms-code').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') { e.preventDefault(); submitSMSVerify(); }
    });
    $('sms-phone').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') { e.preventDefault(); if (state.sms.step !== 'code') startSMSCaptcha(); }
    });

    $('cookie-login-btn').addEventListener('click', () => $('cookie-file').click());
    $('cookie-file').addEventListener('change', async (e) => {
      const files = Array.from(e.target.files || []);
      e.target.value = '';
      if (!files.length) return;
      const parts = [];
      for (const file of files) {
        if (file.size > 2 * 1024 * 1024) { toast(`Cookie 文件「${file.name}」超过 2MB，已跳过`, true); continue; }
        try {
          const text = (await file.text()).trim();
          if (text) parts.push(text);
        } catch (_) { toast(`读取 Cookie 文件「${file.name}」失败`, true); }
      }
      if (!parts.length) return;
      await submitCookie(parts.join('\n\n---\n\n'), files.length > 1 ? `批量 Cookie（${files.length} 个文件）` : files[0].name);
    });

    $('paste-cookie-btn').addEventListener('click', () => {
      $('cookie-text').value = '';
      $('cookie-modal').classList.remove('hidden');
      setTimeout(() => $('cookie-text').focus(), 30);
    });
    $('cookie-close').addEventListener('click', () => $('cookie-modal').classList.add('hidden'));
    $('cookie-cancel').addEventListener('click', () => $('cookie-modal').classList.add('hidden'));
    $('cookie-submit').addEventListener('click', async () => {
      const text = $('cookie-text').value;
      $('cookie-submit').disabled = true;
      const ok = await submitCookie(text, 'pasted-cookie.txt');
      $('cookie-submit').disabled = false;
      if (ok) {
        $('cookie-text').value = '';
        $('cookie-modal').classList.add('hidden');
      }
    });

    $('refresh-btn').addEventListener('click', () => refreshStatus(true));
    $('refresh-cookie-btn').addEventListener('click', refreshCookie);
    $('logout-btn').addEventListener('click', logout);

    $('quit-btn').addEventListener('click', async () => {
      if (hasBusyJobs()) {
        if (!confirm('仍有下载/排队任务，退出将停止全部任务（未完成文件会保留以便断点续传）。确定退出？')) return;
      }
      try { await api('/api/quit', { method: 'POST' }); } catch (_) { /* ignore */ }
      document.querySelectorAll('button, input, select, textarea').forEach((el) => { el.disabled = true; });
      $('job-label').textContent = '程序已退出';
      appendLog('程序已退出，可以关闭此页面。', { progress: false });
    });
  }

  async function init() {
    initTheme();
    bindEvents();
    switchView(viewFromHash(), { initial: true });
    syncControls();
    setQualityOptions([]);
    renderQualityChips([]);
    renderJob();
    renderAccountPool();

    if (!token) {
      $('account-name').textContent = '启动参数无效';
      $('account-sub').textContent = '请通过 bilidl-gui 启动，不要直接打开 index.html';
      appendLog('错误：地址缺少访问令牌，请重新运行 bilidl-gui。', { progress: false });
      return;
    }

    checkAnnouncement();

    try {
      const boot = await api('/api/bootstrap');
      state.boot = boot;
      $('version-badge').textContent = 'v' + (boot.version || '0.0.1');
      $('config-path').textContent = boot.config_path || 'config.json';
      $('config-path').title = boot.config_path || '';
      if (!$('output').value) $('output').value = boot.default_output || 'downloads';
      if (boot.update_apply_failure) {
        const applyMsg = '上次自动更新失败：' + boot.update_apply_failure;
        appendLog(applyMsg, { progress: false });
        alert(applyMsg + '\n\n请检查安装目录权限或手动下载更新包替换文件。');
      }
    } catch (e) {
      appendLog('初始化失败：' + (e.message || '无法连接本地服务'), { progress: false });
      toast('初始化失败：' + (e.message || '无法连接本地服务'), true);
    }
    try {
      const res = await api('/api/settings');
      state.settings = res.settings;
      state.settingsDefaults = res.defaults;
      state.settingsPath = res.path || '';
      applyThemePreference();
      syncClipboardWatch();
      applySettingsDefaultsToForm(false);
      $('settings-path').textContent = state.settingsPath;
    } catch (e) {
      appendLog('读取设置失败，使用内置默认值：' + (e.message || ''), { progress: false });
    }
    syncClipboardWatch();
    updatePreview();

    connectEvents();
    renderSubscriptions();
    loadSubscriptions(true);
    setInterval(() => { if (!document.hidden) loadSubscriptions(true); }, 30000);
    await refreshStatus(false);
    if (state.settings && state.settings.general && state.settings.general.health_check_on_start && state.status && state.status.ok) {
      const acct = state.status.account || {};
      if (acct.logged_in) toast('账号健康检查通过：' + (acct.name || '当前账号已登录'));
      else toast('账号健康检查：当前未登录或 Cookie 已失效', true);
    }
    await refreshJobs();
    try {
      const residues = await api('/api/live-residues');
      if (residues.items && residues.items.length) openLiveResidueModal(residues.items);
    } catch (_) { /* ignore startup scan errors */ }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();