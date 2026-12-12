const API_BASE = '/api/v1'

async function request(path, options = {}) {
  const res = await fetch(`${API_BASE}${path}`, {
    headers: {
      'Content-Type': 'application/json',
      ...options.headers,
    },
    ...options,
  })

  if (res.status === 204) {
    return null
  }

  const data = await res.json().catch(() => null)
  if (!res.ok) {
    throw new Error(data?.error || `Request failed (${res.status})`)
  }
  return data
}

export const api = {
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
  createTarget: (name, url) =>
    request('/targets', { method: 'POST', body: JSON.stringify({ name, url }) }),
  updateTarget: (id, name, url) =>
    request(`/targets/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ name, url }),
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
