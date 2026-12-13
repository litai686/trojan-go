document.getElementById('login').addEventListener('submit', async (e) => {
  e.preventDefault();
  const error = document.getElementById('error');
  error.textContent = '';
  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: {'Content-Type':'application/json','X-Requested-With':'XMLHttpRequest'},
    body: JSON.stringify({token: document.getElementById('token').value.trim()}),
  });
  if (res.ok) { location.href = '/'; return; }
  try { error.textContent = (await res.json()).error || '登录失败'; }
  catch (_) { error.textContent = '登录失败'; }
});
