const API_BASE = '/api/v1'

let onUnauthorized = null

export function setUnauthorizedHandler(fn) {
  onUnauthorized = fn
}

function readCookie(name) {
  const prefix = `${name}=`
  const parts = document.cookie ? document.cookie.split('; ') : []
  for (const part of parts) {
    if (part.startsWith(prefix)) {
      return decodeURIComponent(part.slice(prefix.length))
    }
  }
  return ''
}

async function request(path, options = {}) {
  const method = (options.method || 'GET').toUpperCase()
  const headers = {
    'Content-Type': 'application/json',
    ...options.headers,
  }

  if (method !== 'GET' && method !== 'HEAD' && path !== '/auth/login') {
    const csrf = readCookie('hux_csrf')
    if (csrf) {
      headers['X-CSRF-Token'] = csrf
    }
  }

  const res = await fetch(`${API_BASE}${path}`, {
    credentials: 'same-origin',
    ...options,
    headers,
  })

  if (res.status === 401 && !path.startsWith('/auth/') && onUnauthorized) {
    onUnauthorized()
  }

  if (res.status === 204) {
    return null
  }

  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const err = new Error(data?.error || `Request failed (${res.status})`)
    err.status = res.status
    throw err
  }
  return data
}

export const api = {
  me: () => request('/auth/me'),
  login: (username, password) =>
    request('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request('/auth/logout', { method: 'POST' }),

  listPipes: () => request('/pipes'),
  createPipe: (name) =>
    request('/pipes', { method: 'POST', body: JSON.stringify({ name }) }),
  updatePipe: (id, name) =>
    request(`/pipes/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ name }),
    }),
  deletePipe: (id) =>
    request(`/pipes/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listTargets: () => request('/targets'),
  createTarget: (name, url, secret = '') =>
    request('/targets', {
      method: 'POST',
      body: JSON.stringify({ name, url, secret }),
    }),
  updateTarget: (id, name, url, secret = '') =>
    request(`/targets/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ name, url, secret }),
    }),
  deleteTarget: (id) =>
    request(`/targets/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listConnections: () => request('/connections'),
  createConnection: (pipeId, targetId) =>
    request('/connections', {
      method: 'POST',
      body: JSON.stringify({ pipe_id: pipeId, target_id: targetId }),
    }),
  deleteConnection: (id) =>
    request(`/connections/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listDeliveries: ({
    limit = 50,
    cursor = '',
    status = '',
    pipeId = '',
    targetId = '',
    search = '',
  } = {}) => {
    const params = new URLSearchParams()
    params.set('limit', String(limit))
    params.set('cursor', cursor || '')
    params.set('status', status === 'all' ? '' : status || '')
    params.set('target_id', targetId || '')
    params.set('pipe_id', pipeId || '')
    params.set('search', search || '')
    return request(`/deliveries?${params.toString()}`)
  },
  getDelivery: (id) => request(`/deliveries/${encodeURIComponent(id)}`),
  retryDelivery: (id) =>
    request(`/deliveries/${encodeURIComponent(id)}/retry`, { method: 'POST' }),
  retryAllDLQ: ({ pipeId = '', targetId = '', search = '' } = {}) =>
    request('/deliveries/retry-dlq', {
      method: 'POST',
      body: JSON.stringify({
        pipe_id: pipeId || '',
        target_id: targetId || '',
        search: search || '',
      }),
    }),
}
