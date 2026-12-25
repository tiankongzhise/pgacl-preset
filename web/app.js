/* pgacl-preset 前端：无构建链 vanilla JS，hash 路由 SPA */
'use strict';

// ---------- 基础工具 ----------
const $ = (sel, root) => (root || document).querySelector(sel);
const $$ = (sel, root) => Array.from((root || document).querySelectorAll(sel));

function el(tag, attrs, children) {
  const node = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (k === 'class') node.className = v;
      else if (k === 'text') node.textContent = v;
      else if (k === 'html') node.innerHTML = v;
      else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
      else node.setAttribute(k, v);
    }
  }
  for (const c of children || []) {
    if (c == null) continue;
    node.appendChild(typeof c === 'string' ? document.createTextNode(c) : c);
  }
  return node;
}

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
  });
  let data = null;
  const text = await res.text();
  if (text) { try { data = JSON.parse(text); } catch { data = null; } }
  if (!res.ok) {
    if (res.status === 401 && !path.endsWith('/api/login')) {
      location.hash = '#/login';
      throw new Error('登录已过期');
    }
    throw new Error((data && data.error) || ('请求失败 ' + res.status));
  }
  return data;
}

function toast(msg, isErr) {
  const t = $('#toast');
  t.textContent = msg;
  t.className = isErr ? 'err' : '';
  t.classList.remove('hidden');
  clearTimeout(toast._timer);
  toast._timer = setTimeout(() => t.classList.add('hidden'), 3000);
}

function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g,
    c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function copyText(text) {
  navigator.clipboard.writeText(text).then(
    () => toast('已复制'),
    () => toast('复制失败', true));
}

// ---------- 弹窗 ----------
function openModal(title, bodyNode, onOk, okLabel, cancelLabel, modalClass) {
  $('#modal-title').textContent = title;
  const body = $('#modal-body');
  body.innerHTML = '';
  body.appendChild(bodyNode);
  $('#modal-error').classList.add('hidden');
  $('#modal-ok').textContent = okLabel || '确定';
  $('#modal-cancel').textContent = cancelLabel || '取消';
  $('#modal').className = modalClass || '';
  $('#modal-mask').classList.remove('hidden');
  return new Promise((resolve) => {
    $('#modal-ok').onclick = async () => {
      try {
        const val = await onOk();
        closeModal();
        resolve(val);
      } catch (e) {
        const errBox = $('#modal-error');
        errBox.textContent = e.message;
        errBox.classList.remove('hidden');
      }
    };
    $('#modal-cancel').onclick = () => { closeModal(); resolve(null); };
  });
}
function closeModal() { $('#modal-mask').classList.add('hidden'); }

function field(label, input) {
  return el('label', { class: 'field' }, [el('span', { text: label }), input]);
}
function textInput(value, placeholder, type) {
  const i = el('input', { type: type || 'text' });
  if (value != null) i.value = value;
  if (placeholder) i.placeholder = placeholder;
  return i;
}

// ---------- 路由 ----------
const routes = [
  { pattern: /^#\/login$/, render: renderLogin },
  { pattern: /^#\/presets$/, render: renderPresets },
  { pattern: /^#\/presets\/(\d+)$/, render: (m) => renderPresetDetail(+m[1]) },
  { pattern: /^#\/projects\/(\d+)$/, render: (m) => renderProject(+m[1]) },
  { pattern: /^#\/agent$/, render: renderAgent },
  { pattern: /^#\/audit$/, render: renderAudit },
];

async function route() {
  const hash = location.hash || '#/presets';
  const app = $('#app');
  app.innerHTML = '';
  const m = routes.find(r => r.pattern.test(hash));
  if (!m) { location.hash = '#/presets'; return; }
  const match = hash.match(m.pattern);
  try {
    await m.render(match);
  } catch (e) {
    app.innerHTML = `<div class="card"><div class="error">${esc(e.message)}</div></div>`;
  }
}

function setBreadcrumb(items) {
  const nav = $('#breadcrumb');
  nav.innerHTML = '';
  items.forEach((it, idx) => {
    if (idx > 0) nav.appendChild(el('span', { text: ' / ' }));
    if (it.href) nav.appendChild(el('a', { href: it.href, text: it.text }));
    else nav.appendChild(el('span', { text: it.text }));
  });
}

function showChrome(show) {
  $('#topbar').classList.toggle('hidden', !show);
}

// ---------- 登录 ----------
async function renderLogin() {
  showChrome(false);
  const app = $('#app');
  const user = textInput('', '用户名');
  const pass = el('input', { type: 'password' });
  pass.placeholder = '密码';
  const errBox = el('div', { class: 'error hidden' });
  const btn = el('button', { class: 'primary', type: 'submit', text: '登录' });
  btn.style.width = '100%';
  const form = el('form', {}, [
    field('用户名', user), field('密码', pass), errBox, btn,
  ]);
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errBox.classList.add('hidden');
    try {
      await api('POST', '/api/login', { username: user.value.trim(), password: pass.value });
      location.hash = '#/presets';
    } catch (err) {
      errBox.textContent = err.message;
      errBox.classList.remove('hidden');
    }
  });
  app.appendChild(el('div', { id: 'login-wrap', class: 'card' }, [
    el('h1', { text: 'pgacl-preset' }),
    el('div', { class: 'sub', text: 'PostgreSQL 项目数据库权限管理' }),
    form,
  ]));
}

// ---------- 预设列表 ----------
async function renderPresets() {
  showChrome(true);
  setBreadcrumb([{ text: '预设列表' }]);
  const app = $('#app');
  const card = el('div', { class: 'card' });
  card.appendChild(el('h2', { text: '超管预设' }));
  const toolbar = el('div', { class: 'toolbar' }, [
    el('button', {
      class: 'primary', text: '+ 新建预设',
      onclick: () => openPresetModal(null),
    }),
  ]);
  card.appendChild(toolbar);
  const holder = el('div', { text: '加载中…', class: 'muted' });
  card.appendChild(holder);
  app.appendChild(card);

  const presets = await api('GET', '/api/presets');
  holder.innerHTML = '';
  if (!presets || presets.length === 0) {
    holder.appendChild(el('div', { class: 'empty-tip', text: '还没有预设。点击「新建预设」登记一组 PostgreSQL 超管连接。' }));
    return;
  }
  const table = el('table', {}, [
    el('thead', {}, [el('tr', {}, ['名称', '主机', '端口', '超管用户', '库前缀', 'sslmode', '操作'].map(t => el('th', { text: t })))]),
  ]);
  const tbody = el('tbody');
  for (const p of presets) {
    tbody.appendChild(el('tr', {}, [
      el('td', {}, [el('a', { href: '#/presets/' + p.id, text: p.name })]),
      el('td', { class: 'mono', text: p.host }),
      el('td', { text: String(p.port) }),
      el('td', { class: 'mono', text: p.superuser }),
      el('td', { class: 'mono', text: p.db_prefix }),
      el('td', { text: p.sslmode }),
      el('td', {}, [
        el('button', { class: 'small', text: '编辑', onclick: () => openPresetModal(p) }), ' ',
        el('button', { class: 'small danger', text: '删除', onclick: () => delPreset(p) }),
      ]),
    ]));
  }
  table.appendChild(tbody);
  holder.appendChild(table);
}

function openPresetModal(p) {
  const isEdit = !!p;
  const body = el('div');
  const name = textInput(isEdit ? p.name : '', '例如：阿里云广州');
  const host = textInput(isEdit ? p.host : '', '例如：pgm-xxx.pg.cn-guangzhou.rds.aliyuncs.com');
  const port = el('input', { type: 'number' }); port.value = isEdit ? p.port : 5432;
  const su = textInput(isEdit ? p.superuser : '', '例如：postgres');
  const pw = el('input', { type: 'password' });
  pw.placeholder = isEdit ? '留空表示不变' : '超管密码';
  const mdb = textInput(isEdit ? p.maintenance_db : 'postgres', 'postgres');
  const ssl = el('select', {}, ['prefer', 'require', 'disable', 'verify-ca', 'verify-full'].map(v =>
    el('option', { value: v, text: v, ...(isEdit && p.sslmode === v ? { selected: '' } : {}) })));
  const sslrootcert = textInput(isEdit ? (p.sslrootcert || '') : '', '高级选项：/opt/pgacl-preset/aliyun-rds-ca.pem');
  const caFile = el('input', { type: 'file', accept: '.pem,.crt,.cer,application/x-x509-ca-cert' });
  const caFileTip = el('div', { class: 'muted', text: '可直接选择 CA PEM 文件；保存时自动上传并由服务端保存到受管 ca/ 目录。' });
  caFile.addEventListener('change', () => {
    caFileTip.textContent = caFile.files && caFile.files[0]
      ? '已选择：' + caFile.files[0].name + '（保存时上传；优先于下方手动路径）'
      : '可直接选择 CA PEM 文件；保存时自动上传并由服务端保存到受管 ca/ 目录。';
  });
  const prefix = textInput(isEdit ? p.db_prefix : 'pgacl_', 'pgacl_');
  body.append(
    field('名称', name), field('主机', host), field('端口', port),
    field('超管用户名', su), field('超管密码', pw), field('维护库', mdb),
    field('SSL 模式', ssl), field('上传 CA PEM', el('div', {}, [caFile, caFileTip])),
    field('CA 根证书路径（高级）', sslrootcert), field('数据库前缀', prefix),
    el('div', { class: 'muted', text: '上传 PEM 后服务端会校验证书格式、生成受管路径并自动填写 sslrootcert；替换上传或清空路径保存会清理旧受管文件。手动路径仅用于高级场景，不能指向受管 ca/ 目录。前缀用于识别本工具创建的数据库与角色；存在项目后不可修改。' }),
  );
  openModal(isEdit ? '编辑预设' : '新建预设', body, async () => {
    const payload = {
      name: name.value.trim(), host: host.value.trim(), port: +port.value,
      superuser: su.value.trim(), password: pw.value,
      maintenance_db: mdb.value.trim() || 'postgres',
      sslmode: ssl.value, sslrootcert: sslrootcert.value.trim(), db_prefix: prefix.value.trim() || 'pgacl_',
    };
    const pemFile = caFile.files && caFile.files[0];
    if (pemFile) {
      if (pemFile.size > 1024 * 1024) throw new Error('CA PEM 不能超过 1 MiB');
      payload.sslrootcert_pem = await pemFile.text();
    }
    if (isEdit) {
      await api('PUT', '/api/presets/' + p.id, payload);
      toast('预设已更新');
    } else {
      await api('POST', '/api/presets', payload);
      toast('预设已创建');
    }
    route();
  });
}

async function delPreset(p) {
  if (!confirm(`确认删除预设「${p.name}」？仅删除本地记录，不影响 PG 服务器。`)) return;
  try {
    await api('DELETE', '/api/presets/' + p.id);
    toast('已删除');
    route();
  } catch (e) { toast(e.message, true); }
}

// ---------- 预设详情（项目列表） ----------
async function renderPresetDetail(id) {
  showChrome(true);
  const app = $('#app');
  const preset = await api('GET', '/api/presets/' + id);
  setBreadcrumb([
    { text: '预设列表', href: '#/presets' },
    { text: preset.name },
  ]);

  // 连接信息卡
  const infoCard = el('div', { class: 'card' });
  infoCard.appendChild(el('h2', { text: '预设：' + preset.name }));
  const dl = el('dl', { class: 'conninfo' }, [
    el('dt', { text: '数据库地址' }), el('dd', { text: preset.host }),
    el('dt', { text: '端口' }), el('dd', { text: String(preset.port) }),
    el('dt', { text: '主机' }), el('dd', { text: preset.host + ':' + preset.port }),
    el('dt', { text: '超管用户' }), el('dd', { text: preset.superuser }),
    el('dt', { text: '维护库' }), el('dd', { text: preset.maintenance_db }),
    el('dt', { text: '数据库前缀' }), el('dd', { text: preset.db_prefix }),
    el('dt', { text: 'SSL' }), el('dd', { text: preset.sslmode }),
    el('dt', { text: 'CA 根证书' }), el('dd', { text: preset.sslrootcert || '未配置' }),
  ]);
  infoCard.appendChild(dl);
  const testResult = el('span', { class: 'muted' });
  const testBtn = el('button', {
    class: 'small', text: '测试连接',
    onclick: async () => {
      testBtn.disabled = true;
      testResult.textContent = ' 测试中…';
      try {
        const r = await api('POST', '/api/presets/' + id + '/test');
        testResult.innerHTML = r.ok
          ? ` <span class="ok">✔ 连接成功，PostgreSQL ${esc(r.server_version)}</span>`
          : ` <span class="error">✘ ${esc(r.error)}</span>`;
      } catch (e) {
        testResult.textContent = ' ' + e.message;
      } finally { testBtn.disabled = false; }
    },
  });
  infoCard.appendChild(el('div', { class: 'toolbar' }, [testBtn, testResult]));
  app.appendChild(infoCard);

  // 项目卡
  const card = el('div', { class: 'card' });
  card.appendChild(el('h2', { text: '项目（一个项目 = 一个数据库）' }));
  const newName = textInput('', '项目名，小写字母开头，字母/数字/下划线');
  newName.style.width = '320px';
  const createBtn = el('button', {
    class: 'primary', text: '+ 创建项目数据库',
    onclick: async () => {
      const name = newName.value.trim();
      if (!name) { toast('请输入项目名', true); return; }
      createBtn.disabled = true;
      try {
        await api('POST', `/api/presets/${id}/projects`, { name });
        toast('项目已创建');
        route();
      } catch (e) { toast(e.message, true); createBtn.disabled = false; }
    },
  });
  card.appendChild(el('div', { class: 'toolbar' }, [newName, createBtn]));
  card.appendChild(el('div', {
    class: 'section-desc',
    text: `实际数据库名 = 前缀 + 项目名（如 ${preset.db_prefix}myapp）。创建时自动生成管理员与只读账号。`,
  }));
  const holder = el('div', { text: '加载中…', class: 'muted' });
  card.appendChild(holder);
  app.appendChild(card);

  const projects = await api('GET', `/api/presets/${id}/projects`);
  holder.innerHTML = '';
  const active = (projects || []).filter(p => p.status !== 'deleted');
  if (active.length === 0) {
    holder.appendChild(el('div', { class: 'empty-tip', text: '还没有项目。' }));
    return;
  }
  const table = el('table', {}, [
    el('thead', {}, [el('tr', {}, ['项目名', '数据库', '状态', '服务器存在', '创建时间', '操作'].map(t => el('th', { text: t })))]),
  ]);
  const tbody = el('tbody');
  for (const p of active) {
    const existsCell = p.db_exists == null ? el('span', { class: 'muted', text: '未知' })
      : p.db_exists ? el('span', { class: 'ok', text: '✔ 存在' })
        : el('span', { class: 'error', text: '✘ 缺失' });
    tbody.appendChild(el('tr', {}, [
      el('td', {}, [el('a', { href: '#/projects/' + p.id, text: p.name })]),
      el('td', { class: 'mono', text: p.db_name }),
      el('td', {}, [el('span', { class: 'badge ' + p.status, text: p.status })]),
      el('td', {}, [existsCell]),
      el('td', { class: 'muted', text: p.created_at }),
      el('td', {}, [
        el('button', {
          class: 'small danger', text: '删除项目',
          onclick: () => delProject(p),
        }),
      ]),
    ]));
  }
  table.appendChild(tbody);
  holder.appendChild(table);
}

async function delProject(p) {
  if (!confirm(`确认删除项目「${p.name}」？\n\n将删除数据库 ${p.db_name} 及其全部账号角色（不可恢复）！`)) return;
  try {
    await api('DELETE', '/api/projects/' + p.id);
    toast('项目已删除');
    route();
  } catch (e) { toast(e.message, true); }
}

// ---------- 项目详情 ----------
async function renderProject(id) {
  showChrome(true);
  const app = $('#app');
  const data = await api('GET', '/api/projects/' + id);
  const { project, preset, accounts } = data;
  setBreadcrumb([
    { text: '预设列表', href: '#/presets' },
    { text: preset.name, href: '#/presets/' + preset.id },
    { text: project.name },
  ]);

  // 连接信息
  const infoCard = el('div', { class: 'card' });
  infoCard.appendChild(el('h2', {}, [
    document.createTextNode('项目：' + project.name + ' '),
    el('span', { class: 'badge ' + project.status, text: project.status }),
  ]));
  infoCard.appendChild(el('dl', { class: 'conninfo' }, [
    el('dt', { text: '数据库' }), el('dd', { text: project.db_name }),
    el('dt', { text: '数据库地址' }), el('dd', { text: preset.host }),
    el('dt', { text: '端口' }), el('dd', { text: String(preset.port) }),
    el('dt', { text: '主机' }), el('dd', { text: preset.host + ':' + preset.port }),
    el('dt', { text: '连接串模板' }),
    el('dd', { text: `postgresql://<账号>:<密码>@${preset.host}:${preset.port}/${project.db_name}` }),
  ]));
  const refreshBtn = el('button', {
    class: 'small', text: '刷新授权（收敛漂移）',
    onclick: async () => {
      refreshBtn.disabled = true;
      try {
        const r = await api('POST', `/api/projects/${id}/refresh-grants`);
        toast(`授权已重放（${r.custom_accounts_applied} 个自定义账号）`);
      } catch (e) { toast(e.message, true); } finally { refreshBtn.disabled = false; }
    },
  });
  infoCard.appendChild(el('div', { class: 'toolbar' }, [refreshBtn]));
  app.appendChild(infoCard);

  // 账号列表
  const accCard = el('div', { class: 'card' });
  accCard.appendChild(el('h3', { text: '数据库账号' }));
  const accTable = el('table', {}, [
    el('thead', {}, [el('tr', {}, ['账号', '类型', '密码', '权限概览', '操作'].map(t => el('th', { text: t })))]),
  ]);
  const accBody = el('tbody');
  for (const a of accounts) {
    const pwCell = el('td', {}, [pwViewer(a.password)]);
    const ops = el('td');
    ops.appendChild(el('button', {
      class: 'small', text: '重置密码',
      onclick: async () => {
        if (!confirm(`确认重置 ${a.username} 的密码？旧密码立即失效。`)) return;
        try {
          const r = await api('POST', `/api/accounts/${a.id}/reset-password`);
          toast('密码已重置');
          route();
        } catch (e) { toast(e.message, true); }
      },
    }));
    if (a.kind === 'custom') {
      ops.appendChild(document.createTextNode(' '));
      ops.appendChild(el('button', {
        class: 'small danger', text: '删除',
        onclick: async () => {
          if (!confirm(`确认删除账号 ${a.username}？`)) return;
          try {
            await api('DELETE', '/api/accounts/' + a.id);
            toast('已删除');
            route();
          } catch (e) { toast(e.message, true); }
        },
      }));
    }
    const grantCell = el('td', { class: 'muted' });
    if (a.kind === 'custom') {
      grantCell.textContent = '加载中…';
      api('GET', `/api/accounts/${a.id}/grants`).then(g => {
        grantCell.textContent = grantSummary(g.tables || [], g.defaults);
        grantCell.classList.remove('muted');
      }).catch(() => { grantCell.textContent = '加载失败'; });
    } else {
      grantCell.textContent = a.kind === 'admin' ? '全部表全部权限' : '全部表只读';
    }
    accBody.appendChild(el('tr', {}, [
      el('td', { class: 'mono', text: a.username }),
      el('td', {}, [el('span', { class: 'badge ' + a.kind, text: { admin: '管理员', readonly: '只读', custom: '自定义' }[a.kind] })]),
      pwCell, grantCell, ops,
    ]));
  }
  accTable.appendChild(accBody);
  accCard.appendChild(accTable);

  // 新建自定义账号
  const newLabel = textInput('', '标识，如 etl 或 report');
  newLabel.style.width = '240px';
  accCard.appendChild(el('h3', { text: '新增自定义账号' }));
  accCard.appendChild(el('div', { class: 'toolbar' }, [
    newLabel,
    el('button', {
      class: 'primary', text: '+ 创建',
      onclick: async () => {
        const label = newLabel.value.trim();
        if (!label) { toast('请输入标识', true); return; }
        try {
          await api('POST', `/api/projects/${id}/accounts`, { label });
          toast('账号已创建');
          route();
        } catch (e) { toast(e.message, true); }
      },
    }),
    el('span', { class: 'muted', text: `角色名 = ${project.db_name}_<标识>，创建后在下方配置表权限` }),
  ]));
  app.appendChild(accCard);

  // 授权矩阵（仅自定义账号）：标签页切换，一次只显示一个账号，互不混淆
  const customs = accounts.filter(a => a.kind === 'custom');
  if (customs.length > 0) {
    const tables = await api('GET', `/api/projects/${id}/tables`);
    const tabbar = el('div', { class: 'tabbar' });
    const pane = el('div');
    const built = {};
    let current = null;
    async function select(a, btn) {
      if (current && current.account.id === a.id) return;
      if (current) {
        const currentCard = built[current.account.id];
        if (currentCard && currentCard.isDirty()) {
          const body = el('div', { class: 'modal-warning' }, [
            el('p', { text: `当前对 ${current.account.username} 的授权修改尚未保存，并不会生效。` }),
            el('p', { text: `切换到 ${a.username} 将丢弃这些未保存修改。` }),
          ]);
          const leave = await openModal('存在未保存授权修改', body, async () => true, '丢弃并切换', '留在当前标签');
          if (!leave) return;
          currentCard.discard();
        }
      }
      tabbar.querySelectorAll('button').forEach(b => b.classList.remove('active'));
      btn.classList.add('active');
      pane.textContent = '';
      if (!built[a.id]) {
        pane.appendChild(el('div', { class: 'card', text: '加载授权矩阵…' }));
        built[a.id] = await buildGrantsCard(id, a, tables, project.db_name);
      }
      pane.textContent = '';
      pane.appendChild(built[a.id].node);
      current = { account: a, button: btn };
    }
    customs.forEach((a, i) => {
      const btn = el('button', {
        class: 'tab', type: 'button', text: a.username.replace(project.db_name, '…'),
        onclick: () => select(a, btn),
      });
      tabbar.appendChild(btn);
      if (i === 0) select(a, btn);
    });
    app.appendChild(tabbar);
    app.appendChild(pane);
  } else {
    const tip = el('div', { class: 'card' }, [
      el('h3', { text: '表权限' }),
      el('div', { class: 'empty-tip', text: '创建自定义账号后，这里会出现按表的 SELECT/INSERT/UPDATE/DELETE 授权矩阵。' }),
    ]);
    app.appendChild(tip);
  }
}

// ---------- 审计日志 ----------
async function renderAudit() {
  showChrome(true);
  setBreadcrumb([{ href: '#/presets', text: '预设' }, { text: '审计日志' }]);
  const app = $('#app');

  const actorInput = textInput('', '按操作者过滤');
  const actionInput = textInput('', '按动作过滤，如 login');
  actorInput.style.width = actionInput.style.width = '160px';
  const refreshBtn = el('button', { class: 'primary', text: '查询' });
  const card = el('div', { class: 'card' });
  const fbCard = el('div');
  const tableBox = el('div');

  function renderFallback(data) {
    fbCard.textContent = '';
    if (data.fallback_pending > 0) {
      const box = el('div', { class: 'card warn-card' }, [
        el('div', { html: `<b>检测到 ${data.fallback_pending} 条降级审计日志</b>——审计写库失败期间的事件被暂存到服务器本地文件。` }),
      ]);
      const importBtn = el('button', {
        class: 'primary small', text: '导回审计库',
        onclick: async () => {
          importBtn.disabled = true;
          try {
            const r = await api('POST', '/api/audit-fallback/import');
            toast(`已导回 ${r.imported} 条审计`);
            load();
          } catch (e) { toast(e.message, true); importBtn.disabled = false; }
        },
      });
      box.appendChild(el('div', { class: 'toolbar' }, [importBtn,
        el('span', { class: 'muted', text: '导回后自动清空降级文件' })]));
      fbCard.appendChild(box);
    }
  }

  async function load() {
    const q = new URLSearchParams();
    if (actorInput.value.trim()) q.set('actor', actorInput.value.trim());
    if (actionInput.value.trim()) q.set('action', actionInput.value.trim());
    tableBox.textContent = '加载中…';
    const data = await api('GET', '/api/audit-log?' + q.toString());
    const rows = data.rows || [];
    const tbl = el('table', {}, [el('thead', {}, [el('tr', {},
      ['时间 (UTC)', '操作者', '动作', '对象'].map(t => el('th', { text: t })))])]);
    const tb = el('tbody');
    for (const r of rows) {
      tb.appendChild(el('tr', {}, [
        el('td', { class: 'mono', text: r.at }),
        el('td', { text: r.actor }),
        el('td', {}, [el('span', { class: 'badge ' + (r.action.includes('failed') || r.action.includes('delete') ? 'custom' : 'readonly'), text: r.action })]),
        el('td', { class: 'mono', text: r.detail }),
      ]));
    }
    tbl.appendChild(tb);
    tableBox.textContent = '';
    tableBox.appendChild(tbl);
    if (rows.length === 0) tableBox.appendChild(el('div', { class: 'empty-tip', text: '无匹配记录' }));
    renderFallback(data);
  }

  refreshBtn.onclick = load;
  actionInput.addEventListener('keydown', e => { if (e.key === 'Enter') load(); });
  actorInput.addEventListener('keydown', e => { if (e.key === 'Enter') load(); });
  card.appendChild(el('h3', { text: '审计日志' }));
  card.appendChild(el('div', { class: 'section-desc', text: '全部敏感操作（登录成功/失败、预设与项目增删、授权变更、密码重置）的不可抵赖记录，最新在前。运行日志在服务器 pgacl.log 文件。' }));
  card.appendChild(el('div', { class: 'toolbar' }, [actorInput, actionInput, refreshBtn]));
  card.appendChild(tableBox);
  app.appendChild(fbCard);
  app.appendChild(card);
  await load();
}

const PW_MASK = '••••••••••••';

function pwViewer(password) {
  const span = el('span', { class: 'mono', text: PW_MASK });
  let shown = false;
  const eye = el('button', {
    class: 'link small', text: '显示', type: 'button',
    onclick: () => {
      shown = !shown;
      span.textContent = shown ? password : PW_MASK;
      eye.textContent = shown ? '隐藏' : '显示';
    },
  });
  eye.style.cssText = 'background:none;border:none;color:#2f6fed;cursor:pointer;font-size:12px';
  const copy = el('button', {
    class: 'link small', text: '复制', type: 'button',
    onclick: () => copyText(password),
  });
  copy.style.cssText = 'background:none;border:none;color:#2f6fed;cursor:pointer;font-size:12px';
  return el('div', { class: 'pw-cell' }, [span, eye, copy]);
}

// wildcardMatch 通配符匹配：`*` 任意序列、`?` 单字符；逗号/空格分隔多组；
// 不含通配符时按子串匹配（隐含前后补 *）。大小写不敏感（仅作为筛选便利，非安全机制）。
function wildcardMatch(patterns, text) {
  const parts = String(patterns || '').split(/[,，\s]+/).filter(Boolean);
  if (parts.length === 0) return true;
  const lower = text.toLowerCase();
  return parts.some(p => {
    p = p.toLowerCase();
    if (!p.includes('*') && !p.includes('?')) p = '*' + p + '*';
    const re = new RegExp('^' +
      p.replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\*/g, '.*').replace(/\?/g, '.') + '$');
    return re.test(lower);
  });
}

// grantSummary 生成权限概览一行文，如「10 表：读10 增10；新表默认:读」
function grantSummary(tables, defaults) {
  const names = { can_select: '读', can_insert: '增', can_update: '改', can_delete: '删' };
  const keys = Object.keys(names);
  let any = 0;
  const counts = { can_select: 0, can_insert: 0, can_update: 0, can_delete: 0 };
  for (const t of tables) {
    let has = false;
    for (const k of keys) if (t[k]) { counts[k]++; has = true; }
    if (has) any++;
  }
  let text = any === 0 ? '未授权任何表'
    : `${any} 表：` + keys.filter(k => counts[k] > 0).map(k => names[k] + counts[k]).join(' ');
  if (defaults) {
    const dp = keys.filter(k => defaults[k]).map(k => names[k]).join('');
    if (dp) text += `；新表默认:${dp}`;
  }
  return text;
}

async function buildGrantsCard(projectID, account, tables, dbName) {
  const card = el('div', { class: 'card' });
  card.appendChild(el('h3', { text: `表权限矩阵：${account.username}` }));
  const grants = await api('GET', `/api/accounts/${account.id}/grants`);
  const grantMap = {};
  for (const g of grants.tables || []) grantMap[g.table_name] = g;
  const adminRole = dbName + '_admin';

  card.appendChild(el('div', {
    class: 'section-desc',
    text: `勾选即授权。筛选：直接输入按包含匹配；或用通配符——user_* 前缀、*_log 后缀、*log* 包含、? 单字符，逗号分隔多组。列头「全/反/清」只作用于当前筛选出的行。「未来新表默认权限」只对项目管理员账号 ${adminRole} 之后创建的表自动生效；postgres 或其他角色创建的表不会自动授权。`,
  }));
  const dirtyWarn = el('div', {
    class: 'unsaved-warning hidden',
    text: `当前对 ${account.username} 的修改尚未保存，并不会生效。点击「保存授权」后才会应用到 PostgreSQL。`,
  });
  card.appendChild(dirtyWarn);

  // 行状态：tr 引用 + 四个复选框，筛选只控制显示，不影响已勾选状态
  const rows = [];
  function cb(checked) {
    const c = el('input', { type: 'checkbox' });
    c.checked = !!checked;
    return c;
  }

  // 筛选条
  const filterInput = textInput('', '直接输入即包含匹配；user_* 前缀 / *_log 后缀');
  filterInput.style.width = '300px';
  const filterStat = el('span', { class: 'muted' });
  function visibleRows() {
    return rows.filter(r => r.tr.style.display !== 'none');
  }
  function applyFilter() {
    const q = filterInput.value.trim();
    let shown = 0;
    for (const r of rows) {
      const hit = wildcardMatch(q, r.name);
      r.tr.style.display = hit ? '' : 'none';
      if (hit) shown++;
    }
    filterStat.textContent = `显示 ${shown}/${rows.length} 张表`;
  }
  filterInput.addEventListener('input', applyFilter);
  card.appendChild(el('div', { class: 'toolbar' }, [
    el('span', { text: '筛选', class: 'muted' }), filterInput, filterStat,
  ]));

  const table = el('table', { class: 'matrix' });
  const tbody = el('tbody');

  // 列级批量操作：仅作用于当前可见（筛选命中）行
  function bulkApply(colKey, op) {
    for (const r of visibleRows()) {
      const box = r[colKey];
      if (op === 'all') box.checked = true;
      else if (op === 'none') box.checked = false;
      else if (op === 'invert') box.checked = !box.checked;
    }
    refreshDirty();
  }
  function bulkHeader(label, colKey) {
    const mkBtn = (text, op, title) => el('button', {
      class: 'bulk-btn', text, type: 'button', title,
      onclick: () => bulkApply(colKey, op),
    });
    return el('th', {}, [
      el('div', { text: label, style: 'margin-bottom:2px' }),
      el('div', { class: 'bulk-group' }, [
        mkBtn('全', 'all', `筛选出的行全部授予 ${label}`),
        mkBtn('反', 'invert', `筛选出的行反转 ${label} 勾选`),
        mkBtn('清', 'none', `筛选出的行全部取消 ${label}`),
      ]),
    ]);
  }

  table.appendChild(el('thead', {}, [el('tr', {}, [
    el('th', { text: '表名' }),
    bulkHeader('SELECT', 'cs'),
    bulkHeader('INSERT', 'ci'),
    bulkHeader('UPDATE', 'cu'),
    bulkHeader('DELETE', 'cd'),
  ])]));

  if (!tables || tables.length === 0) {
    tbody.appendChild(el('tr', {}, [el('td', { colspan: '5', class: 'empty-tip', text: '库中还没有表。用管理员账号建表后刷新本页。' })]));
  }
  for (const t of tables || []) {
    const g = grantMap[t.name] || {};
    const cs = cb(g.can_select), ci = cb(g.can_insert), cu = cb(g.can_update), cd = cb(g.can_delete);
    const tr = el('tr', {}, [
      el('td', { class: 'mono', text: t.name }),
      el('td', {}, [cs]), el('td', {}, [ci]), el('td', {}, [cu]), el('td', {}, [cd]),
    ]);
    rows.push({ name: t.name, cs, ci, cu, cd, tr });
    tbody.appendChild(tr);
  }
  // 默认权限行（不属于表行，不参与筛选与批量操作）
  const d = grants.defaults || {};
  const ds = cb(d.can_select), di = cb(d.can_insert), du = cb(d.can_update), dd = cb(d.can_delete);
  tbody.appendChild(el('tr', { class: 'defaults-row' }, [
    el('td', {}, [
      el('div', { text: '未来新表默认权限' }),
      el('div', { class: 'defaults-hint', text: `仅 ${adminRole} 创建的表生效；postgres/其他角色不生效` }),
    ]),
    el('td', {}, [ds]), el('td', {}, [di]), el('td', {}, [du]), el('td', {}, [dd]),
  ]));
  function snapshotState() {
    return {
      tables: rows.map(r => ({
        name: r.name,
        cs: r.cs.checked, ci: r.ci.checked,
        cu: r.cu.checked, cd: r.cd.checked,
      })),
      defaults: {
        cs: ds.checked, ci: di.checked,
        cu: du.checked, dd: dd.checked,
      },
    };
  }
  function sameState(a, b) {
    return JSON.stringify(a) === JSON.stringify(b);
  }
  function restoreState(state) {
    const byName = {};
    for (const t of state.tables) byName[t.name] = t;
    for (const r of rows) {
      const s = byName[r.name];
      if (!s) continue;
      r.cs.checked = s.cs;
      r.ci.checked = s.ci;
      r.cu.checked = s.cu;
      r.cd.checked = s.cd;
    }
    ds.checked = state.defaults.cs;
    di.checked = state.defaults.ci;
    du.checked = state.defaults.cu;
    dd.checked = state.defaults.dd;
    refreshDirty();
  }
  let savedState = snapshotState();
  let dirty = false;
  function refreshDirty() {
    dirty = !sameState(snapshotState(), savedState);
    dirtyWarn.classList.toggle('hidden', !dirty);
  }
  function watch(box) {
    box.addEventListener('change', refreshDirty);
  }
  for (const r of rows) [r.cs, r.ci, r.cu, r.cd].forEach(watch);
  [ds, di, du, dd].forEach(watch);

  table.appendChild(tbody);
  card.appendChild(table);
  applyFilter();

  const saveBtn = el('button', {
    class: 'primary', text: '保存授权',
    onclick: async () => {
      saveBtn.disabled = true;
      const payload = {
        tables: rows.map(r => ({
          table_name: r.name,
          can_select: r.cs.checked, can_insert: r.ci.checked,
          can_update: r.cu.checked, can_delete: r.cd.checked,
        })),
        defaults: {
          can_select: ds.checked, can_insert: di.checked,
          can_update: du.checked, can_delete: dd.checked,
        },
      };
      const submittedState = snapshotState();
      try {
        await api('PUT', `/api/accounts/${account.id}/grants`, payload);
        savedState = submittedState;
        refreshDirty();
        toast('授权已保存并应用');
      } catch (e) { toast(e.message, true); } finally { saveBtn.disabled = false; }
    },
  });
  card.appendChild(el('div', { class: 'toolbar', style: 'margin-top:12px' }, [saveBtn]));
  return {
    node: card,
    isDirty: () => dirty,
    discard: () => restoreState(savedState),
  };
}

// ---------- Agent token 与反馈 ----------
function feedbackStatusBadge(status) {
  const cls = { pending: 'warn', valid: 'active', rejected: 'error' }[status] || 'custom';
  const text = { pending: '待处理', valid: '有效', rejected: '已拒绝' }[status] || status;
  return el('span', { class: 'badge ' + cls, text });
}

function agentContractURL() {
  return location.origin + '/api/agent/contract';
}

function tokenUsageStatus(t) {
  if (t.usage_status) return t.usage_status;
  return t.used_at ? 'used' : 'unused';
}

function tokenValidityStatus(t) {
  if (t.validity_status) return t.validity_status;
  if (t.status === 'revoked') return 'revoked';
  if (t.status === 'expired') return 'expired';
  return 'valid';
}

function agentUsageBadge(status) {
  const cls = status === 'used' ? 'neutral' : 'admin';
  const text = status === 'used' ? '已使用' : '未使用';
  return el('span', { class: 'badge ' + cls, text });
}

function agentValidityBadge(status) {
  const cls = { valid: 'active', expired: 'warn', revoked: 'error' }[status] || 'custom';
  const text = { valid: '有效', expired: '已过期', revoked: '已吊销' }[status] || status;
  return el('span', { class: 'badge ' + cls, text });
}

function textareaInput(value, placeholder, rows) {
  const t = el('textarea', { rows: rows || 4 });
  if (value != null) t.value = value;
  if (placeholder) t.placeholder = placeholder;
  return t;
}

async function renderAgent() {
  showChrome(true);
  setBreadcrumb([{ text: 'Agent 接入' }]);
  const app = $('#app');
  app.innerHTML = '';
  const contractURL = agentContractURL();
  app.appendChild(el('div', { class: 'card' }, [
    el('h2', { text: 'Agent 接入' }),
    el('div', { class: 'section-desc', text: '为受信任的自动化 agent 签发一次性、短时效、绑定预设的 provisioning token；并处理 agent 提交的能力缺口反馈。token 明文只在创建后展示一次。' }),
    el('dl', { class: 'conninfo' }, [
      el('dt', { text: '公开契约地址' }),
      el('dd', {}, [el('a', { href: contractURL, target: '_blank', rel: 'noopener', text: contractURL })]),
    ]),
    el('div', { class: 'toolbar' }, [
      el('button', { class: 'small', text: '复制契约地址', onclick: () => copyText(contractURL) }),
      el('span', { class: 'muted', text: '该地址无需管理员登录；agent 应先读取它获取 machine-readable contract。' }),
    ]),
  ]));

  const tokenCard = el('div', { class: 'card' });
  tokenCard.appendChild(el('h2', { text: '一次性 access token' }));
  tokenCard.appendChild(el('div', { class: 'toolbar' }, [
    el('button', {
      class: 'primary', text: '+ 创建 token',
      onclick: async () => {
        try { await openAgentTokenCreate(); } catch (e) { toast(e.message, true); }
      },
    }),
    el('button', { text: '刷新', onclick: () => renderAgent() }),
  ]));
  tokenCard.appendChild(el('div', {
    class: 'section-desc',
    text: '使用状态只表示 provisioning 是否已消费；有效状态只表示 token 是否未过期且未吊销。已使用不等于失效：feedback 在 token 仍有效时仍可提交，provisioning 仍只有一次。',
  }));
  const tokenBox = el('div');
  tokenCard.appendChild(tokenBox);
  app.appendChild(tokenCard);

  const feedbackCard = el('div', { class: 'card' });
  feedbackCard.appendChild(el('h2', { text: 'Agent 能力反馈' }));
  feedbackCard.appendChild(el('div', { class: 'section-desc', text: 'feedback 用于后续功能迭代评估；拒绝时必须填写理由。' }));
  const feedbackBox = el('div');
  feedbackCard.appendChild(feedbackBox);
  app.appendChild(feedbackCard);

  const [tokens, feedback] = await Promise.all([
    api('GET', '/api/agent-tokens'),
    api('GET', '/api/agent-feedback'),
  ]);
  renderAgentTokenTable(tokenBox, tokens || []);
  renderAgentFeedbackTable(feedbackBox, feedback || []);
}

async function openAgentTokenCreate() {
  const presets = await api('GET', '/api/presets');
  if (!presets || presets.length === 0) throw new Error('请先创建超管预设');
  const preset = el('select', {}, presets.map(p => el('option', { value: String(p.id), text: `${p.name} (${p.host}:${p.port})` })));
  const expires = el('input', { type: 'number', min: '10', max: '120', value: '30' });
  const project = textInput('', '可选；填写后 token 只能开通该项目名');
  const note = textInput('', '可选备注，最长 100 字');
  const body = el('div', {}, [
    field('绑定预设', preset),
    field('有效期（分钟，10-120）', expires),
    field('固定项目名（可选）', project),
    field('备注（可选）', note),
    el('div', { class: 'muted', text: '创建后请立即复制明文 token；列表不会保存或展示明文/hash。' }),
  ]);
  const created = await openModal('创建 agent token', body, async () => {
    const minutes = parseInt(expires.value, 10);
    if (!Number.isInteger(minutes) || minutes < 10 || minutes > 120) throw new Error('有效期必须是 10-120 分钟整数');
    return api('POST', '/api/agent-tokens', {
      preset_id: parseInt(preset.value, 10),
      expires_in_minutes: minutes,
      project_name: project.value.trim(),
      note: note.value.trim(),
    });
  }, '创建');
  if (created) {
    showAgentTokenOnce(created);
    try { await renderAgent(); } catch (e) { toast(e.message, true); }
  }
}

function buildAgentGuide(tokenInfo) {
  const baseURL = location.origin;
  const contractURL = agentContractURL();
  const projectName = tokenInfo.project_name || '<choose_project_name>';
  const projectRule = tokenInfo.project_name
    ? `该 token 固定项目名为 ${tokenInfo.project_name}；请求中的 project_name 可省略或必须等于该值。`
    : '该 token 未固定项目名；必须按契约规则填写 project_name（小写字母开头，仅小写字母/数字/下划线，2-41 字符）。';
  return `pgacl-preset agent 使用指南

注意：本指南包含一次性 access token 明文和数据库使用说明，请按秘密处理；只通过安全渠道交给受信任 agent，不要公开发送或提交到 git。

服务地址：${baseURL}
公开契约：GET ${contractURL}
该契约无需管理员登录。必须先读取契约 JSON，并以其中的 contract_version、request_schema、response_schema 和错误语义为准。

access token：
${tokenInfo.token}

token 有效期至：${tokenInfo.expires_at || '见创建时设置'}
${projectRule}

调用步骤：

1. 获取 machine-readable contract

GET ${contractURL}

2. 创建项目数据库和账号

POST ${baseURL}/api/agent/provision
Authorization: Bearer ${tokenInfo.token}
Content-Type: application/json

请求示例（字段约束以第 1 步获取的 contract 为准）：
{
  "project_name": "${projectName}",
  "requester": "your-agent-name",
  "reason": "create isolated database for this task",
  "access_request": {
    "admin": true,
    "readonly": true,
    "custom_accounts": [
      {
        "label": "app",
        "default_grants": {
          "select": true,
          "insert": true,
          "update": false,
          "delete": false
        }
      }
    ]
  }
}

access_request 中 admin/readonly/custom_accounts 至少申请一种。custom_accounts 最多 5 个；default_grants 只作用于之后由项目管理员在 public schema 创建的新表，不支持既有表授权。请按实际任务最小必要原则调整账号类型与权限，不要照抄不需要的权限。

重要一次性语义：第一次通过格式、项目名、权限申请和 preset 可用性校验的 provisioning 请求就会消费 token；即使后续 PostgreSQL 创建失败，该 token 也不能再次用于 provisioning。成功响应只包含本次申请账号的用户名、密码和连接信息；这些密码必须按秘密保护。

3. 能力不足时提交 feedback

POST ${baseURL}/api/agent/feedback
Authorization: Bearer ${tokenInfo.token}
Content-Type: application/json

请求示例：
{
  "requester": "your-agent-name",
  "missing_capability": "missing capability name",
  "need": "why this capability is needed",
  "context": "optional context"
}

feedback 不消耗 token。已经用于 provisioning 但未过期、未吊销的 token 仍可提交 feedback；过期或吊销后不能使用。

安全要求：
- 只在 HTTPS 或受信内网中调用；不要在不可信明文网络发送 token 或数据库密码。
- 不要在 requester、reason、feedback 中填写 token、数据库密码、PEM 密钥或其他秘密。
- token 只能创建绑定 preset 下的一个新项目，不能查询、修改或删除既有项目，也不能登录 WebUI。`;
}

function showAgentTokenOnce(tokenInfo) {
  const token = tokenInfo.token;
  const input = el('input', { type: 'text', readonly: '', value: token, class: 'mono' });
  const guideArea = el('textarea', { rows: '18', readonly: '', class: 'mono' });
  const guideWrap = el('div', { class: 'hidden', style: 'margin-top:12px' }, [
    field('agent 使用指南（含 token 明文）', guideArea),
    el('button', { text: '复制使用指南', onclick: () => copyText(guideArea.value) }),
  ]);
  const genGuideBtn = el('button', {
    text: '生成 agent 使用指南',
    onclick: () => {
      guideArea.value = buildAgentGuide(tokenInfo);
      guideWrap.classList.remove('hidden');
      toast('使用指南已生成');
    },
  });
  const body = el('div', {}, [
    el('div', { class: 'modal-warning', text: '这是 token 明文唯一一次展示。关闭后无法再次查看；使用指南也包含 token 明文，请与 token 同级按秘密处理。' }),
    el('div', { style: 'margin-top:12px' }, [field('access token', input)]),
    el('div', { class: 'toolbar' }, [
      el('button', { text: '复制 token', onclick: () => copyText(token) }),
      genGuideBtn,
    ]),
    guideWrap,
  ]);
  input.addEventListener('focus', () => input.select());
  guideArea.addEventListener('focus', () => guideArea.select());
  openModal('token 创建成功', body, async () => true, '我已保存', undefined, 'wide');
}

function renderAgentTokenTable(box, tokens) {
  box.innerHTML = '';
  if (tokens.length === 0) {
    box.appendChild(el('div', { class: 'empty-tip', text: '还没有 agent token。' }));
    return;
  }
  const table = el('table');
  table.appendChild(el('thead', {}, [el('tr', {}, [
    el('th', { text: 'ID' }), el('th', { text: '预设' }), el('th', { text: '项目名限制' }),
    el('th', { text: '使用状态' }), el('th', { text: '有效状态' }),
    el('th', { text: '创建时间' }), el('th', { text: '过期时间' }),
    el('th', { text: '备注' }), el('th', { text: '操作' }),
  ])]));
  const tbody = el('tbody');
  for (const t of tokens) {
    const usageStatus = tokenUsageStatus(t);
    const validityStatus = tokenValidityStatus(t);
    const revokeBtn = el('button', {
      class: 'small danger', text: '吊销',
      onclick: async () => {
        if (!confirm(`确认吊销 token #${t.id}？吊销后立即不能 provisioning/feedback。`)) return;
        try {
          await api('POST', `/api/agent-tokens/${t.id}/revoke`);
          toast('token 已吊销');
          renderAgent();
        } catch (e) { toast(e.message, true); }
      },
    });
    tbody.appendChild(el('tr', {}, [
      el('td', { text: String(t.id) }),
      el('td', {}, [el('a', { href: '#/presets/' + t.preset_id, text: t.preset_name || ('#' + t.preset_id) })]),
      el('td', { class: 'mono', text: t.project_name || '（agent 申请时填写）' }),
      el('td', {}, [agentUsageBadge(usageStatus)]),
      el('td', {}, [agentValidityBadge(validityStatus)]),
      el('td', { text: t.created_at }),
      el('td', { text: t.expires_at }),
      el('td', { text: t.note || '' }),
      el('td', {}, usageStatus === 'unused' && validityStatus === 'valid' ? [revokeBtn] : [el('span', { class: 'muted', text: '-' })]),
    ]));
  }
  table.appendChild(tbody);
  box.appendChild(table);
}

function renderAgentFeedbackTable(box, feedback) {
  box.innerHTML = '';
  if (feedback.length === 0) {
    box.appendChild(el('div', { class: 'empty-tip', text: '还没有 agent feedback。' }));
    return;
  }
  const table = el('table');
  table.appendChild(el('thead', {}, [el('tr', {}, [
    el('th', { text: 'ID' }), el('th', { text: '时间' }), el('th', { text: 'requester' }),
    el('th', { text: '缺失能力' }), el('th', { text: '需求' }), el('th', { text: 'context' }),
    el('th', { text: '状态' }), el('th', { text: '处理信息' }), el('th', { text: '操作' }),
  ])]));
  const tbody = el('tbody');
  for (const f of feedback) {
    const validBtn = el('button', {
      class: 'small', text: '有效',
      onclick: async () => {
        if (!confirm(`确认把 feedback #${f.id} 标记为有效？`)) return;
        try {
          await api('PUT', `/api/agent-feedback/${f.id}/status`, { status: 'valid' });
          toast('已标记为有效');
          renderAgent();
        } catch (e) { toast(e.message, true); }
      },
    });
    const rejectBtn = el('button', {
      class: 'small danger', text: '拒绝',
      onclick: () => openRejectFeedback(f),
    });
    const handled = f.status === 'pending' ? '' :
      `${f.resolved_by || ''} ${f.resolved_at || ''}${f.rejection_reason ? '：' + f.rejection_reason : ''}`;
    tbody.appendChild(el('tr', {}, [
      el('td', { text: String(f.id) }),
      el('td', { text: f.created_at }),
      el('td', { text: f.requester || '-' }),
      el('td', { class: 'mono', text: f.missing_capability }),
      el('td', { text: f.need }),
      el('td', { text: f.context || '-' }),
      el('td', {}, [feedbackStatusBadge(f.status)]),
      el('td', { text: handled || '-' }),
      el('td', {}, f.status === 'pending' ? [validBtn, ' ', rejectBtn] : [el('span', { class: 'muted', text: '-' })]),
    ]));
  }
  table.appendChild(tbody);
  box.appendChild(table);
}

async function openRejectFeedback(f) {
  const reason = textareaInput('', '必填，说明为什么拒绝该能力需求（最长 500 字）', 5);
  const body = el('div', {}, [
    el('div', { class: 'section-desc', text: `拒绝 feedback #${f.id}：${f.missing_capability}` }),
    field('拒绝理由', reason),
  ]);
  const done = await openModal('拒绝 agent feedback', body, async () => {
    const value = reason.value.trim();
    if (!value) throw new Error('拒绝理由必填');
    if (value.length > 500) throw new Error('拒绝理由最长 500 字');
    return api('PUT', `/api/agent-feedback/${f.id}/status`, { status: 'rejected', rejection_reason: value });
  }, '确认拒绝');
  if (done) {
    toast('已拒绝');
    renderAgent();
  }
}


// ---------- 顶栏 ----------
async function boot() {
  $('#btn-logout').onclick = async () => {
    try { await api('POST', '/api/logout'); } catch { /* 忽略 */ }
    location.hash = '#/login';
  };
  $('#btn-change-pw').onclick = openChangePassword;
  window.addEventListener('hashchange', route);
  // 会话探测
  try {
    const me = await api('GET', '/api/me');
    $('#whoami').textContent = me.username;
    if (!location.hash || location.hash === '#/login') location.hash = '#/presets';
  } catch {
    if (location.hash !== '#/login') location.hash = '#/login';
  }
  // 无论 hash 是否变化（相同 hash 不触发 hashchange）都直接渲染一次
  route();
}

function openChangePassword() {
  const oldPw = el('input', { type: 'password' });
  const newPw = el('input', { type: 'password' });
  const newPw2 = el('input', { type: 'password' });
  const body = el('div', {}, [
    field('原密码', oldPw), field('新密码（至少 8 位）', newPw), field('重复新密码', newPw2),
  ]);
  openModal('修改登录密码', body, async () => {
    if (newPw.value !== newPw2.value) throw new Error('两次输入的新密码不一致');
    await api('POST', '/api/change-password', { old_password: oldPw.value, new_password: newPw.value });
    toast('密码已修改');
  });
}

boot();
