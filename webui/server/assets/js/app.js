const app = document.getElementById('app');
const api = async (path, options = {}) => {
  const res = await fetch(path, {
    ...options,
    headers: {'Content-Type': 'application/json', 'X-Requested-With': 'XMLHttpRequest', ...(options.headers || {})},
  });
  if (res.status === 401) { location.href = '/login'; throw new Error('未登录'); }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
};
document.getElementById('logout')?.addEventListener('click', async (event) => {
  event.preventDefault();
  try {
    await fetch('/api/v1/auth/logout', { method: 'POST', headers: { 'X-Requested-With': 'XMLHttpRequest' } });
  } catch (_) {}
  location.href = '/login';
});
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const fmtBytes = (n) => { n = Number(n || 0); const u = ['B','KB','MB','GB','TB']; let i = 0; while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; } return `${n.toFixed(i ? 1 : 0)} ${u[i]}`; };

async function overview() {
  const [o, r] = await Promise.all([api('/api/v1/overview'), api('/api/v1/runtime')]);
  app.innerHTML = `<div class="grid">
    <div class="card"><h2>核心状态</h2><p>${esc(r.status)}</p><p class="muted">PID ${esc(r.pid || 0)}</p>
      <div class="row"><button id="start">启动</button><button id="restart" class="secondary">重启</button><button id="stop" class="secondary">停止</button></div></div>
    <div class="card"><h2>服务端</h2><p>${esc(o.local_addr)}:${esc(o.local_port)}</p><p class="muted">用户 ${esc(o.users)}，在线 ${esc(o.online)}</p></div>
    <div class="card"><h2>流量</h2><p>总计 ${fmtBytes(o.traffic)}</p></div>
    </div><div class="card"><h2>健康提醒</h2><ul id="health"></ul></div>`;
  const health = document.getElementById('health');
  (o.health || []).forEach(x => { const li = document.createElement('li'); li.textContent = x; health.appendChild(li); });
  document.getElementById('start').onclick = () => api('/api/v1/runtime/start', {method:'POST', body:'{}'}).then(overview);
  document.getElementById('stop').onclick = () => api('/api/v1/runtime/stop', {method:'POST', body:'{}'}).then(overview);
  document.getElementById('restart').onclick = () => api('/api/v1/runtime/restart', {method:'POST', body:'{}'}).then(overview);
}

async function clients() {
  const data = await api('/api/v1/clients');
  app.innerHTML = `<div class="card"><h2>客户端</h2>
    <form id="create" class="grid"><div><label>用户名</label><input name="username"></div>
    <div><label>密码（留空生成）</label><input name="password"></div>
    <div><label>配额（-1 不限，0 禁用）</label><input name="quota" type="number" value="-1"></div>
    <div><label>IP 限制（0 不限）</label><input name="ipLimit" type="number" value="0"></div>
    <div><label>上行限速 bytes/s</label><input name="speedLimitUp" type="number" value="0"></div>
    <div><label>下行限速 bytes/s</label><input name="speedLimitDown" type="number" value="0"></div>
    <div><label>备注</label><input name="note"></div><div><button>创建</button></div></form>
    <table><thead><tr><th>用户名</th><th>配额</th><th>流量</th><th>在线</th><th>操作</th></tr></thead><tbody id="rows"></tbody></table></div>`;
  const rows = document.getElementById('rows');
  (data.items || []).forEach(c => {
    const tr = document.createElement('tr');
    tr.innerHTML = `<td>${esc(c.username)}</td><td>${c.quota < 0 ? '不限' : fmtBytes(c.quota)}</td><td>↓${fmtBytes(c.download)} ↑${fmtBytes(c.upload)}</td><td>${c.online ? '在线' : '离线'}</td><td><button class="secondary">删除</button></td>`;
    tr.querySelector('button').onclick = () => api(`/api/v1/clients/${encodeURIComponent(c.hash)}`, {method:'DELETE'}).then(clients);
    rows.appendChild(tr);
  });
  document.getElementById('create').onsubmit = async (e) => {
    e.preventDefault(); const f = new FormData(e.target);
    try {
      const created = await api('/api/v1/clients', {method:'POST', body: JSON.stringify({
        username:f.get('username'), password:f.get('password'), quota:Number(f.get('quota')),
        ipLimit:Number(f.get('ipLimit')), speedLimitUp:Number(f.get('speedLimitUp')), speedLimitDown:Number(f.get('speedLimitDown')), note:f.get('note')})});
      const username = (created.client && created.client.username) || f.get('username');
      if (created.password) alert(`客户端已创建\n用户名：${username}\n密码：${created.password}`);
      clients();
    } catch (err) {
      alert(err.message || String(err));
    }
  };
}

async function certs() {
  const data = await api('/api/v1/certs');
  app.innerHTML = `<div class="card"><h2>证书</h2>
    <form id="upload"><label>名称</label><input name="name" placeholder="example.com"><label>证书 PEM</label><textarea name="cert" rows="5"></textarea><label>私钥 PEM</label><textarea name="key" rows="5"></textarea><button>上传</button></form>
    <table><thead><tr><th>名称</th><th>到期</th><th>激活</th><th>操作</th></tr></thead><tbody id="rows"></tbody></table></div>`;
  const rows = document.getElementById('rows');
  (data.items || []).forEach(c => {
    const tr = document.createElement('tr');
    tr.innerHTML = `<td>${esc(c.name)}</td><td>${new Date(c.notAfter*1000).toLocaleString()}</td><td>${c.active ? '是' : ''}</td><td></td>`;
    if (!c.active) { const b = document.createElement('button'); b.textContent = '应用'; b.onclick = () => api(`/api/v1/certs/${encodeURIComponent(c.id)}/apply`, {method:'POST'}).then(certs); tr.querySelector('td:last-child').appendChild(b); }
    const d = document.createElement('button'); d.textContent = '删除'; d.className='secondary'; d.onclick = () => api(`/api/v1/certs/${encodeURIComponent(c.id)}`, {method:'DELETE'}).then(certs); tr.querySelector('td:last-child').appendChild(d);
    rows.appendChild(tr);
  });
  document.getElementById('upload').onsubmit = async (e) => {
    e.preventDefault(); const f = new FormData(e.target);
    const form = new FormData(); form.set('name', f.get('name')); form.set('cert_pem', f.get('cert')); form.set('key_pem', f.get('key'));
    await fetch('/api/v1/certs', {method:'POST', body:form, headers:{'X-Requested-With':'XMLHttpRequest'}});
    certs();
  };
}

async function settings() {
  const data = await api('/api/v1/settings');
  const c = data.config || {};
  app.innerHTML = `<div class="card"><h2>设置</h2><form id="form" class="grid">
    <div><label>监听地址</label><input name="local_addr" value="${esc(c.local_addr)}"></div><div><label>监听端口</label><input name="local_port" type="number" value="${esc(c.local_port)}"></div>
    <div><label>回退地址</label><input name="remote_addr" value="${esc(c.remote_addr)}"></div><div><label>回退端口</label><input name="remote_port" type="number" value="${esc(c.remote_port)}"></div>
    <div><label>日志级别</label><input name="log_level" type="number" value="${esc(c.log_level)}"></div><div><label>日志保留天数</label><input name="log_retention_days" type="number" value="${esc(c.log_retention_days)}"></div>
    <div><label>SNI</label><input name="sni" value="${esc(c.sni)}"></div><div><label>ALPN</label><input name="alpn" value="${esc((c.alpn||[]).join(','))}"></div>
    <div><button>保存</button></div><div><button type="button" class="secondary" id="restart">保存并重启</button></div></form></div>`;
  const saveForm = async () => {
    const f = new FormData(document.getElementById('form'));
    const next = {...c, local_addr:f.get('local_addr'), local_port:Number(f.get('local_port')), remote_addr:f.get('remote_addr'), remote_port:Number(f.get('remote_port')), log_level:Number(f.get('log_level')), log_retention_days:Number(f.get('log_retention_days')), sni:f.get('sni'), alpn:String(f.get('alpn')).split(',').map(s=>s.trim()).filter(Boolean)};
    await api('/api/v1/settings', {method:'PUT', body:JSON.stringify(next)});
  };
  document.getElementById('form').onsubmit = async (e) => {
    e.preventDefault();
    try { await saveForm(); settings(); }
    catch (err) { alert(err.message || String(err)); }
  };
  document.getElementById('restart').onclick = async () => {
    try {
      await saveForm();
      await api('/api/v1/runtime/restart', {method:'POST', body:'{}'});
      settings();
    } catch (err) {
      alert(err.message || String(err));
    }
  };
}

async function logs() {
  const data = await api('/api/v1/logs?limit=300');
  app.innerHTML = `<div class="card"><h2>日志</h2><div class="row"><button class="secondary" id="clear">清空</button><button class="secondary" id="refresh">刷新</button></div><pre>${esc((data.items||[]).map(x => `${new Date(x.ts).toLocaleString()} [${x.level}] ${x.text}`).join('\n'))}</pre></div>`;
  document.getElementById('clear').onclick = () => api('/api/v1/logs/clear', {method:'POST', body:'{}'}).then(logs);
  document.getElementById('refresh').onclick = logs;
}

const routes = { overview, clients, certs, settings, logs };
function render() {
  const name = (location.hash || '#overview').slice(1);
  (routes[name] || overview)().catch(err => { app.innerHTML = `<div class="card error">${esc(err.message)}</div>`; });
}
window.addEventListener('hashchange', render);
render();
