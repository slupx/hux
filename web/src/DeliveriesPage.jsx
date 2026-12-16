import { useCallback, useEffect, useState } from 'react'
import { ArrowRight, ChevronDown, RefreshCw, RotateCcw, Search, X } from 'lucide-react'
import { api } from './api'

const PAGE_LIMIT = 50

function formatRelativeTime(iso) {
  if (!iso) return '—'
  const ts = new Date(iso).getTime()
  if (Number.isNaN(ts)) return '—'
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000))
  if (diffSec < 5) return 'just now'
  if (diffSec < 60) return `${diffSec}s ago`
  const diffMin = Math.floor(diffSec / 60)
  if (diffMin < 60) return `${diffMin}m ago`
  const diffHr = Math.floor(diffMin / 60)
  if (diffHr < 24) return `${diffHr}h ago`
  const diffDay = Math.floor(diffHr / 24)
  return `${diffDay}d ago`
}

function formatExactTime(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function formatShortId(id) {
  if (!id || id.length <= 10) return id || ''
  return `${id.slice(0, 4)}…${id.slice(-4)}`
}

function formatBody(raw) {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

export default function DeliveriesPage({
  pipes,
  targets,
  selectedId,
  onSelectId,
}) {
  // Filter state
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState('all')
  const [pipeFilter, setPipeFilter] = useState('')
  const [targetFilter, setTargetFilter] = useState('')

  // List state
  const [items, setItems] = useState([])
  const [nextCursor, setNextCursor] = useState(null)
  const [hasMore, setHasMore] = useState(false)
  const [loading, setLoading] = useState(true)
  const [loadingMore, setLoadingMore] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  // Retry all DLQ inline confirmation
  const [confirmRetryDLQ, setConfirmRetryDLQ] = useState(false)
  const [retryingDLQ, setRetryingDLQ] = useState(false)

  // Copy feedback
  const [copiedId, setCopiedId] = useState(null)

  // Detail panel state
  const [detail, setDetail] = useState(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailError, setDetailError] = useState('')
  const [replaying, setReplaying] = useState(false)

  // 300ms debounce for search input
  useEffect(() => {
    const timer = setTimeout(() => {
      setDebouncedSearch(searchInput.trim())
    }, 300)
    return () => clearTimeout(timer)
  }, [searchInput])

  // Close detail panel on Esc
  useEffect(() => {
    if (!selectedId) return
    function onKeyDown(e) {
      if (e.key === 'Escape') {
        onSelectId(null)
        setDetail(null)
        setDetailError('')
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [selectedId, onSelectId])

  const loadList = useCallback(
    async ({ cursor = '', append = false } = {}) => {
      if (append) {
        setLoadingMore(true)
      } else {
        setLoading(true)
      }
      setError('')

      try {
        const res = await api.listDeliveries({
          limit: PAGE_LIMIT,
          cursor,
          status: statusFilter,
          pipeId: pipeFilter,
          targetId: targetFilter,
          search: debouncedSearch,
        })
        const nextItems = res?.items || []
        setItems((prev) => (append ? [...prev, ...nextItems] : nextItems))
        setNextCursor(res?.next_cursor || null)
        setHasMore(Boolean(res?.has_more))
      } catch (err) {
        setError(err.message || 'Failed to load deliveries')
      } finally {
        setLoading(false)
        setLoadingMore(false)
      }
    },
    [statusFilter, pipeFilter, targetFilter, debouncedSearch],
  )

  useEffect(() => {
    let active = true
    ;(async () => {
      setLoading(true)
      setError('')
      try {
        const res = await api.listDeliveries({
          limit: PAGE_LIMIT,
          cursor: '',
          status: statusFilter,
          pipeId: pipeFilter,
          targetId: targetFilter,
          search: debouncedSearch,
        })
        if (!active) return
        setItems(res?.items || [])
        setNextCursor(res?.next_cursor || null)
        setHasMore(Boolean(res?.has_more))
      } catch (err) {
        if (active) setError(err.message || 'Failed to load deliveries')
      } finally {
        if (active) setLoading(false)
      }
    })()
    return () => {
      active = false
    }
  }, [statusFilter, pipeFilter, targetFilter, debouncedSearch])

  const fetchDetail = useCallback(async (id) => {
    setDetailLoading(true)
    setDetailError('')
    try {
      const data = await api.getDelivery(id)
      setDetail(data)
    } catch (err) {
      setDetailError(err.message || 'Failed to load delivery details')
    } finally {
      setDetailLoading(false)
    }
  }, [])

  // Load details when selectedId is restored (e.g. returning from Pipes page)
  useEffect(() => {
    if (!selectedId) return
    let active = true
    ;(async () => {
      setDetailLoading(true)
      setDetailError('')
      try {
        const data = await api.getDelivery(selectedId)
        if (active) setDetail(data)
      } catch (err) {
        if (active) setDetailError(err.message || 'Failed to load delivery details')
      } finally {
        if (active) setDetailLoading(false)
      }
    })()
    return () => {
      active = false
    }
  }, [selectedId])

  function handleSelectRow(id) {
    if (id === selectedId) {
      fetchDetail(id)
      return
    }
    setDetail(null)
    onSelectId(id)
  }

  function handleCloseDetail() {
    onSelectId(null)
    setDetail(null)
    setDetailError('')
  }

  async function handleReplay() {
    if (!selectedId) return
    setReplaying(true)
    setDetailError('')
    try {
      await api.retryDelivery(selectedId)
      await Promise.all([fetchDetail(selectedId), loadList({ cursor: '', append: false })])
    } catch (err) {
      setDetailError(err.message || 'Failed to replay delivery')
    } finally {
      setReplaying(false)
    }
  }

  async function handleRetryAllDLQ() {
    setRetryingDLQ(true)
    setError('')
    setNotice('')
    try {
      const res = await api.retryAllDLQ({
        pipeId: pipeFilter,
        targetId: targetFilter,
        search: debouncedSearch,
      })
      const count = res?.requeued ?? 0
      setNotice(count > 0 ? `Requeued ${count} DLQ ${count === 1 ? 'delivery' : 'deliveries'}.` : 'No matching DLQ deliveries to retry.')
      setConfirmRetryDLQ(false)
      await loadList({ cursor: '', append: false })
      if (selectedId) {
        fetchDetail(selectedId)
      }
    } catch (err) {
      setError(err.message || 'Failed to retry DLQ deliveries')
    } finally {
      setRetryingDLQ(false)
    }
  }

  async function handleCopyId(e, id) {
    e.stopPropagation()
    try {
      await navigator.clipboard.writeText(id)
      setCopiedId(id)
      setTimeout(() => {
        setCopiedId((cur) => (cur === id ? null : cur))
      }, 1200)
    } catch {
      setError('Could not copy delivery ID')
    }
  }

  const headerEntries = detail?.event?.headers ? Object.entries(detail.event.headers) : []

  return (
    <div className="deliveries-shell">
      <div className="deliveries-filter-sticky">
        <div className="deliveries-filter-bar">
        <div className="filter-controls">
          <div className="search-field">
            <Search size={14} strokeWidth={2} className="search-icon" />
            <input
              type="text"
              className="input search-input"
              placeholder="Search errors or response bodies…"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              aria-label="Search deliveries"
            />
          </div>

          <div className="select-wrap">
            <select
              className="select filter-select"
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              aria-label="Filter by status"
            >
              <option value="all">Status: all</option>
              <option value="delivered">delivered</option>
              <option value="pending">pending</option>
              <option value="processing">processing</option>
              <option value="dlq">dlq</option>
            </select>
            <ChevronDown size={14} strokeWidth={2} className="select-chevron" />
          </div>

          <div className="select-wrap">
            <select
              className="select filter-select"
              value={pipeFilter}
              onChange={(e) => setPipeFilter(e.target.value)}
              aria-label="Filter by pipe"
            >
              <option value="">All pipes</option>
              {pipes.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name || p.slug}
                </option>
              ))}
            </select>
            <ChevronDown size={14} strokeWidth={2} className="select-chevron" />
          </div>

          <div className="select-wrap">
            <select
              className="select filter-select"
              value={targetFilter}
              onChange={(e) => setTargetFilter(e.target.value)}
              aria-label="Filter by target"
            >
              <option value="">All targets</option>
              {targets.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>
            <ChevronDown size={14} strokeWidth={2} className="select-chevron" />
          </div>
        </div>

        <div className="filter-actions">
          <button
            type="button"
            className="btn"
            onClick={() => loadList({ cursor: '', append: false })}
            disabled={loading || loadingMore}
          >
            <RefreshCw size={14} strokeWidth={2} />
            Refresh
          </button>

          {confirmRetryDLQ ? (
            <div className="actions-inline">
              <button
                type="button"
                className="btn btn-primary"
                onClick={handleRetryAllDLQ}
                disabled={retryingDLQ}
              >
                {retryingDLQ ? 'Retrying…' : 'Confirm retry'}
              </button>
              <button
                type="button"
                className="btn"
                onClick={() => setConfirmRetryDLQ(false)}
                disabled={retryingDLQ}
              >
                Cancel
              </button>
            </div>
          ) : (
            <button
              type="button"
              className="btn"
              onClick={() => setConfirmRetryDLQ(true)}
              disabled={loading || retryingDLQ}
            >
              <RotateCcw size={14} strokeWidth={2} />
              Retry all DLQ
            </button>
          )}
        </div>
        </div>
      </div>

      {error && (
        <div className="error-bar" role="alert">
          <span>{error}</span>
          <button type="button" className="btn-text" onClick={() => setError('')}>
            Dismiss
          </button>
        </div>
      )}

      {notice && (
        <div className="notice-bar" role="status">
          <span>{notice}</span>
          <button type="button" className="btn-text" onClick={() => setNotice('')}>
            Dismiss
          </button>
        </div>
      )}

      <div className="deliveries-split">
        <section className="deliveries-list-pane" aria-label="Deliveries list">
          {loading ? (
            <div className="empty">Loading deliveries…</div>
          ) : items.length === 0 ? (
            <div className="empty">
              <p>No deliveries match the current filters.</p>
            </div>
          ) : (
            <>
              <div className="deliveries-table-wrap">
                <table className="deliveries-table">
                  <thead>
                    <tr>
                      <th>Status</th>
                      <th>Route</th>
                      <th className="col-num">Attempts</th>
                      <th>Time</th>
                      <th className="col-id">ID</th>
                    </tr>
                  </thead>
                  <tbody>
                    {items.map((item) => {
                      const isSelected = selectedId === item.id
                      const shortId = formatShortId(item.id)
                      return (
                        <tr
                          key={item.id}
                          className={`delivery-row ${isSelected ? 'selected' : ''}`}
                          onClick={() => handleSelectRow(item.id)}
                        >
                          <td>
                            <span className={`status-badge status-${item.status}`}>
                              {item.status}
                            </span>
                          </td>
                          <td className="route-cell">
                            <span className="route-pipe">{item.pipe_name || item.pipe_slug}</span>
                            <ArrowRight size={12} strokeWidth={2} className="route-arrow" />
                            <span className="route-target">{item.target_name}</span>
                          </td>
                          <td className="col-num mono-cell">{item.attempt_count}</td>
                          <td className="time-cell" title={formatExactTime(item.created_at)}>
                            {formatRelativeTime(item.created_at)}
                          </td>
                          <td className="col-id">
                            <button
                              type="button"
                              className="id-copy-btn"
                              onClick={(e) => handleCopyId(e, item.id)}
                              title={`Copy ${item.id}`}
                            >
                              {copiedId === item.id ? 'copied' : shortId}
                            </button>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>

              {hasMore && (
                <div className="load-more-row">
                  <button
                    type="button"
                    className="btn"
                    onClick={() => loadList({ cursor: nextCursor || '', append: true })}
                    disabled={loadingMore}
                  >
                    {loadingMore ? 'Loading…' : 'Load more'}
                  </button>
                </div>
              )}
            </>
          )}
        </section>

        {selectedId ? (
          <aside className="delivery-detail-pane" aria-label="Delivery details">
            <div className="detail-header">
              <div className="detail-header-left">
                {detail && (
                  <span className={`status-badge status-${detail.status}`}>
                    {detail.status}
                  </span>
                )}
                <button
                  type="button"
                  className="id-copy-btn"
                  onClick={(e) => handleCopyId(e, selectedId)}
                  title={`Copy ${selectedId}`}
                >
                  {copiedId === selectedId ? 'copied' : formatShortId(selectedId)}
                </button>
              </div>

              <div className="detail-header-actions">
                <button
                  type="button"
                  className="btn-icon"
                  onClick={() => fetchDetail(selectedId)}
                  disabled={detailLoading}
                  aria-label="Refresh delivery details"
                  title="Refresh"
                >
                  <RefreshCw size={14} strokeWidth={2} />
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  onClick={handleReplay}
                  disabled={replaying || detailLoading}
                >
                  <RotateCcw size={12} strokeWidth={2.2} />
                  {replaying ? 'Replaying…' : 'Replay'}
                </button>
                <button
                  type="button"
                  className="btn-icon"
                  onClick={handleCloseDetail}
                  aria-label="Close detail panel"
                  title="Close (Esc)"
                >
                  <X size={15} strokeWidth={2} />
                </button>
              </div>
            </div>

            {detailError && (
              <div className="detail-error" role="alert">
                {detailError}
              </div>
            )}

            {detailLoading && !detail ? (
              <div className="detail-loading">Loading details…</div>
            ) : detail ? (
              <div className="detail-body">
                <div className="detail-meta-strip">
                  <div className="detail-route">
                    <span className="route-pipe">{detail.pipe_name || detail.pipe_slug}</span>
                    <ArrowRight size={12} strokeWidth={2} className="route-arrow" />
                    <span className="route-target">{detail.target_name}</span>
                  </div>
                  <div className="detail-target-url">{detail.target_url}</div>
                  <div className="detail-event-row">
                    <span className="detail-event-label">event_id</span>
                    <button
                      type="button"
                      className="id-copy-btn detail-event-id"
                      onClick={(e) => handleCopyId(e, detail.event_id)}
                      title={`Copy ${detail.event_id}`}
                    >
                      {copiedId === detail.event_id ? 'copied' : detail.event_id}
                    </button>
                  </div>
                </div>

                <section className="detail-section">
                  <div className="detail-section-head">
                    <h2 className="detail-section-title">Event Payload</h2>
                    <span className="detail-section-meta">
                      {detail.event.method} · {formatExactTime(detail.event.received_at)}
                    </span>
                  </div>

                  <pre className="code-block">
                    {detail.event.raw_body ? formatBody(detail.event.raw_body) : '(empty body)'}
                  </pre>

                  <div className="detail-subsection">
                    <h3 className="detail-subsection-title">Request Headers</h3>
                    {headerEntries.length === 0 ? (
                      <div className="detail-muted">No headers recorded</div>
                    ) : (
                      <div className="headers-table">
                        {headerEntries.map(([key, values]) => (
                          <div key={key} className="header-row">
                            <span className="header-key">{key}</span>
                            <span className="header-val">
                              {Array.isArray(values) ? values.join(', ') : String(values)}
                            </span>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                </section>

                <section className="detail-section">
                  <div className="detail-section-head">
                    <h2 className="detail-section-title">
                      Attempt History ({detail.attempts.length})
                    </h2>
                  </div>

                  {detail.attempts.length === 0 ? (
                    <div className="detail-muted">No attempts recorded yet.</div>
                  ) : (
                    <div className="attempts-list">
                      {detail.attempts.map((attempt, index) => {
                        const is2xx =
                          attempt.status_code !== null &&
                          attempt.status_code >= 200 &&
                          attempt.status_code < 300
                        return (
                          <div key={attempt.id} className="attempt-card">
                            <div className="attempt-head">
                              <div className="attempt-head-left">
                                <span className="attempt-index">#{index + 1}</span>
                                <span
                                  className={`http-badge ${is2xx ? 'http-ok' : 'http-err'}`}
                                >
                                  {attempt.status_code !== null ? attempt.status_code : 'ERR'}
                                </span>
                                <span className="attempt-duration">{attempt.duration_ms} ms</span>
                              </div>
                              <span
                                className="attempt-time"
                                title={formatExactTime(attempt.created_at)}
                              >
                                {formatRelativeTime(attempt.created_at)}
                              </span>
                            </div>

                            {attempt.error_message && (
                              <div className="attempt-error">{attempt.error_message}</div>
                            )}

                            {attempt.response_body && (
                              <pre className="code-block code-block-sm">
                                {formatBody(attempt.response_body)}
                              </pre>
                            )}
                          </div>
                        )
                      })}
                    </div>
                  )}
                </section>
              </div>
            ) : null}
          </aside>
        ) : (
          <aside className="delivery-detail-pane delivery-detail-empty" aria-label="Delivery details">
            Select a delivery to inspect its payload and attempts.
          </aside>
        )}
      </div>
    </div>
  )
}
