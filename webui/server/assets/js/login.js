document.getElementById('login-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const token = document.getElementById('token').value.trim();
  const error = document.getElementById('error');
  error.textContent = '';
  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: {'Content-Type': 'application/json', 'X-Requested-With': 'XMLHttpRequest'},
    body: JSON.stringify({token}),
  });
  if (res.ok) {
    location.href = '/';
    return;
  }
  try { error.textContent = (await res.json()).error || '登录失败'; }
  catch { error.textContent = '登录失败'; }
});
