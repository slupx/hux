import { useCallback, useEffect, useMemo, useState } from 'react'
import { LogOut, Plus } from 'lucide-react'
import { api, setUnauthorizedHandler } from './api'
import DeliveriesPage from './DeliveriesPage'
import LoginPage from './LoginPage'
import PipeDiagram from './PipeDiagram'
import TargetsPanel from './TargetsPanel'

function pageFromPath() {
  return window.location.pathname === '/deliveries' ? 'deliveries' : 'pipes'
}

export default function App() {
  const [authStatus, setAuthStatus] = useState('checking') // 'checking' | 'authenticated' | 'unauthenticated'
  const [page, setPage] = useState(pageFromPath) // 'pipes' | 'deliveries'
  const [pipes, setPipes] = useState([])
  const [targets, setTargets] = useState([])
  const [connections, setConnections] = useState([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const [showNewPipe, setShowNewPipe] = useState(false)
  const [newPipeName, setNewPipeName] = useState('')
  const [copiedPipeId, setCopiedPipeId] = useState(null)
  const [selectedDeliveryId, setSelectedDeliveryId] = useState(null)

  const fetchWorkspace = useCallback(async () => {
    const [pipesData, targetsData, connsData] = await Promise.all([
      api.listPipes(),
      api.listTargets(),
      api.listConnections(),
    ])
    setPipes(pipesData || [])
    setTargets(targetsData || [])
    setConnections(connsData || [])
  }, [])

  useEffect(() => {
    function onPopState() {
      setPage(pageFromPath())
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [])

  function navigate(nextPage) {
    const nextPath = nextPage === 'deliveries' ? '/deliveries' : '/'
    if (window.location.pathname !== nextPath) {
      window.history.pushState({}, '', nextPath)
    }
    setPage(nextPage)
  }

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setPipes([])
      setTargets([])
      setConnections([])
      setSelectedDeliveryId(null)
      setAuthStatus('unauthenticated')
    })
    return () => setUnauthorizedHandler(null)
  }, [])

  useEffect(() => {
    let active = true
    ;(async () => {
      try {
        await api.me()
        if (active) setAuthStatus('authenticated')
      } catch {
        if (active) setAuthStatus('unauthenticated')
      }
    })()
    return () => {
      active = false
    }
  }, [])

  useEffect(() => {
    if (authStatus !== 'authenticated') return
    let active = true
    ;(async () => {
      try {
        await fetchWorkspace()
      } catch (err) {
        if (active) setError(err.message || 'Failed to load workspace')
      } finally {
        if (active) setLoading(false)
      }
    })()
    return () => {
      active = false
    }
  }, [authStatus, fetchWorkspace])

  async function handleLogout() {
    try {
      await api.logout()
    } catch {
      // Clear local session view regardless of network errors.
    }
    setPipes([])
    setTargets([])
    setConnections([])
    setSelectedDeliveryId(null)
    window.location.href = '/'
  }

  const targetsById = useMemo(() => {
    const map = new Map()
    for (const t of targets) {
      map.set(t.id, t)
    }
    return map
  }, [targets])

  const connectionsByPipe = useMemo(() => {
    const map = new Map()
    for (const c of connections) {
      const list = map.get(c.pipe_id) || []
      list.push(c)
      map.set(c.pipe_id, list)
    }
    return map
  }, [connections])

  async function handleCreatePipe(e) {
    e.preventDefault()
    const name = newPipeName.trim()
    if (!name) return
    setBusy(true)
    setError('')
    try {
      const created = await api.createPipe(name)
      setPipes((prev) => [created, ...prev])
      setNewPipeName('')
      setShowNewPipe(false)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function handleRenamePipe(id, name) {
    setBusy(true)
    setError('')
    try {
      const updated = await api.updatePipe(id, name)
      setPipes((prev) => prev.map((p) => (p.id === id ? updated : p)))
      return true
    } catch (err) {
      setError(err.message)
      return false
    } finally {
      setBusy(false)
    }
  }

  async function handleDeletePipe(id) {
    setBusy(true)
    setError('')
    try {
      await api.deletePipe(id)
      setPipes((prev) => prev.filter((p) => p.id !== id))
      setConnections((prev) => prev.filter((c) => c.pipe_id !== id))
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function handleCreateTarget(name, url, secret) {
    setBusy(true)
    setError('')
    try {
      const created = await api.createTarget(name, url, secret)
      setTargets((prev) => [created, ...prev])
      return true
    } catch (err) {
      setError(err.message)
      return false
    } finally {
      setBusy(false)
    }
  }

  async function handleUpdateTarget(id, name, url, secret) {
    setBusy(true)
    setError('')
    try {
      const updated = await api.updateTarget(id, name, url, secret)
      setTargets((prev) => prev.map((t) => (t.id === id ? updated : t)))
      return true
    } catch (err) {
      setError(err.message)
      return false
    } finally {
      setBusy(false)
    }
  }

  async function handleDeleteTarget(id) {
    setBusy(true)
    setError('')
    try {
      await api.deleteTarget(id)
      setTargets((prev) => prev.filter((t) => t.id !== id))
      setConnections((prev) => prev.filter((c) => c.target_id !== id))
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function handleConnect(pipeId, targetId) {
    if (!targetId) return
    setBusy(true)
    setError('')
    try {
      const conn = await api.createConnection(pipeId, targetId)
      setConnections((prev) => [...prev, conn])
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function handleDisconnect(connectionId) {
    setBusy(true)
    setError('')
    try {
      await api.deleteConnection(connectionId)
      setConnections((prev) => prev.filter((c) => c.id !== connectionId))
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function handleCopyURL(pipe) {
    const url = `${window.location.origin}/in/${pipe.slug}`
    try {
      await navigator.clipboard.writeText(url)
      setCopiedPipeId(pipe.id)
      setTimeout(() => {
        setCopiedPipeId((cur) => (cur === pipe.id ? null : cur))
      }, 1500)
    } catch {
      setError('Could not copy URL to clipboard')
    }
  }

  if (authStatus === 'checking') {
    return (
      <div className="login-shell">
        <div className="login-checking">Loading…</div>
      </div>
    )
  }

  if (authStatus === 'unauthenticated') {
    return (
      <LoginPage
        onSuccess={() => {
          setLoading(true)
          setAuthStatus('authenticated')
        }}
      />
    )
  }

  return (
    <div className="app">
      <div className="topbar-wrap">
        <header className="topbar">
          <span className="brand">
            <img src="/favicon.svg" alt="" className="brand-icon" />
            hux
          </span>
          <span className="topbar-divider" />
          <nav className="nav" aria-label="Primary">
            <button
              type="button"
              className={`nav-btn ${page === 'pipes' ? 'active' : ''}`}
              onClick={() => navigate('pipes')}
            >
              Pipes
            </button>
            <button
              type="button"
              className={`nav-btn ${page === 'deliveries' ? 'active' : ''}`}
              onClick={() => navigate('deliveries')}
            >
              Deliveries
            </button>
          </nav>
          <span className="topbar-divider topbar-divider-end" />
          <button
            type="button"
            className="btn-icon topbar-logout"
            onClick={handleLogout}
            aria-label="Sign out"
            title="Sign out"
          >
            <LogOut size={14} strokeWidth={2} />
          </button>
        </header>
      </div>

      {page === 'pipes' ? (
        <div className="pipes-layout">
          <main className="pipes-main">
            {error && (
              <div className="error-bar" role="alert">
                <span>{error}</span>
                <button type="button" className="btn-text" onClick={() => setError('')}>
                  Dismiss
                </button>
              </div>
            )}

            <div className="page-head">
              <h1 className="page-title">Pipes</h1>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => setShowNewPipe((v) => !v)}
              >
                {showNewPipe ? (
                  'Cancel'
                ) : (
                  <>
                    <Plus size={14} strokeWidth={2.2} />
                    New pipe
                  </>
                )}
              </button>
            </div>

            {showNewPipe && (
              <form className="create-card" onSubmit={handleCreatePipe}>
                <div className="create-row">
                  <input
                    className="input"
                    placeholder="Pipe name"
                    value={newPipeName}
                    onChange={(e) => setNewPipeName(e.target.value)}
                    autoFocus
                  />
                  <button
                    type="submit"
                    className="btn btn-primary"
                    disabled={busy || !newPipeName.trim()}
                  >
                    Create
                  </button>
                </div>
              </form>
            )}

            {loading ? (
              <div className="empty">Loading…</div>
            ) : pipes.length === 0 ? (
              <div className="empty">
                <p>No pipes yet.</p>
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => setShowNewPipe(true)}
                >
                  Create pipe
                </button>
              </div>
            ) : (
              <div className="pipes-list">
                {pipes.map((pipe) => {
                  const pipeConns = connectionsByPipe.get(pipe.id) || []
                  return (
                    <PipeDiagram
                      key={pipe.id}
                      pipe={pipe}
                      connections={pipeConns}
                      targetsById={targetsById}
                      busy={busy}
                      copied={copiedPipeId === pipe.id}
                      onRename={handleRenamePipe}
                      onDelete={handleDeletePipe}
                      onConnect={handleConnect}
                      onDisconnect={handleDisconnect}
                      onCopyURL={handleCopyURL}
                    />
                  )
                })}
              </div>
            )}
          </main>

          <TargetsPanel
            targets={targets}
            busy={busy}
            onCreate={handleCreateTarget}
            onUpdate={handleUpdateTarget}
            onDelete={handleDeleteTarget}
          />
        </div>
      ) : (
        <main className="deliveries-page">
          <DeliveriesPage
            pipes={pipes}
            targets={targets}
            selectedId={selectedDeliveryId}
            onSelectId={setSelectedDeliveryId}
          />
        </main>
      )}
    </div>
  )
}
