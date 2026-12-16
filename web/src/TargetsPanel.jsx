import { useState } from 'react'
import { Check, Copy, Lock, Pencil, Plus, Shuffle, X } from 'lucide-react'

function generateSecret() {
  const bytes = new Uint8Array(24)
  window.crypto.getRandomValues(bytes)
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `whsec_${hex}`
}

export default function TargetsPanel({
  targets,
  busy,
  onCreate,
  onUpdate,
  onDelete,
}) {
  const [showCreate, setShowCreate] = useState(false)
  const [newName, setNewName] = useState('')
  const [newURL, setNewURL] = useState('')
  const [newSecret, setNewSecret] = useState('')

  const [editingId, setEditingId] = useState(null)
  const [editName, setEditName] = useState('')
  const [editURL, setEditURL] = useState('')
  const [editSecret, setEditSecret] = useState('')
  const [confirmDeleteId, setConfirmDeleteId] = useState(null)
  const [copiedSecret, setCopiedSecret] = useState('')

  async function submitCreate(e) {
    e.preventDefault()
    const name = newName.trim()
    const url = newURL.trim()
    const secret = newSecret.trim()
    if (!name || !url) return
    const ok = await onCreate(name, url, secret)
    if (ok) {
      setNewName('')
      setNewURL('')
      setNewSecret('')
      setShowCreate(false)
    }
  }

  function startEdit(target) {
    setEditingId(target.id)
    setEditName(target.name)
    setEditURL(target.url)
    setEditSecret(target.secret || '')
    setConfirmDeleteId(null)
  }

  async function submitEdit(e, id) {
    e.preventDefault()
    const name = editName.trim()
    const url = editURL.trim()
    const secret = editSecret.trim()
    if (!name || !url) return
    const ok = await onUpdate(id, name, url, secret)
    if (ok) {
      setEditingId(null)
    }
  }

  async function copySecret(key, value) {
    if (!value) return
    try {
      await navigator.clipboard.writeText(value)
      setCopiedSecret(key)
      setTimeout(() => setCopiedSecret((cur) => (cur === key ? '' : cur)), 1400)
    } catch {
      // Ignore clipboard permission errors
    }
  }

  function handleDragStart(e, targetId) {
    e.dataTransfer.setData('text/plain', targetId)
    e.dataTransfer.effectAllowed = 'copy'
  }

  return (
    <aside className="targets-panel" aria-label="Targets">
      <div className="panel-head">
        <span className="panel-heading">Targets</span>
        <button
          type="button"
          className="btn btn-sm btn-primary"
          onClick={() => setShowCreate((v) => !v)}
        >
          {showCreate ? (
            <>
              <X size={13} strokeWidth={2} />
              Close
            </>
          ) : (
            <>
              <Plus size={13} strokeWidth={2.2} />
              New
            </>
          )}
        </button>
      </div>

      {showCreate && (
        <form className="panel-form" onSubmit={submitCreate}>
          <input
            className="input"
            placeholder="Name"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            autoFocus
          />
          <input
            className="input input-mono"
            placeholder="https://example.com/hook"
            value={newURL}
            onChange={(e) => setNewURL(e.target.value)}
          />
          <div className="secret-row">
            <input
              className="input input-mono"
              placeholder="Secret (optional)"
              value={newSecret}
              onChange={(e) => setNewSecret(e.target.value)}
              aria-label="Webhook signing secret"
            />
            <button
              type="button"
              className="btn-icon secret-btn"
              onClick={() => setNewSecret(generateSecret())}
              title="Generate random secret"
              aria-label="Generate random secret"
            >
              <Shuffle size={13} strokeWidth={2} />
            </button>
            {newSecret && (
              <button
                type="button"
                className="btn-icon secret-btn"
                onClick={() => copySecret('new', newSecret)}
                title="Copy secret"
                aria-label="Copy secret"
              >
                {copiedSecret === 'new' ? (
                  <Check size={13} strokeWidth={2} />
                ) : (
                  <Copy size={13} strokeWidth={2} />
                )}
              </button>
            )}
          </div>
          <button
            type="submit"
            className="btn btn-sm btn-primary btn-full"
            disabled={busy || !newName.trim() || !newURL.trim()}
          >
            Add target
          </button>
        </form>
      )}

      <div className="panel-list">
        {targets.length === 0 ? (
          <div className="panel-empty">
            No targets yet. Add one and drag it onto a pipe.
          </div>
        ) : (
          targets.map((target) => (
            <div
              key={target.id}
              className="panel-target"
              draggable={editingId !== target.id}
              onDragStart={(e) => handleDragStart(e, target.id)}
              data-tooltip={editingId !== target.id ? target.url : undefined}
            >
              {editingId === target.id ? (
                <form
                  className="panel-edit-form"
                  onSubmit={(e) => submitEdit(e, target.id)}
                >
                  <input
                    className="input"
                    value={editName}
                    onChange={(e) => setEditName(e.target.value)}
                    autoFocus
                  />
                  <input
                    className="input input-mono"
                    value={editURL}
                    onChange={(e) => setEditURL(e.target.value)}
                  />
                  <div className="secret-row">
                    <input
                      className="input input-mono"
                      placeholder="Secret (optional)"
                      value={editSecret}
                      onChange={(e) => setEditSecret(e.target.value)}
                      aria-label="Webhook signing secret"
                    />
                    <button
                      type="button"
                      className="btn-icon secret-btn"
                      onClick={() => setEditSecret(generateSecret())}
                      title="Generate random secret"
                      aria-label="Generate random secret"
                    >
                      <Shuffle size={13} strokeWidth={2} />
                    </button>
                    {editSecret && (
                      <button
                        type="button"
                        className="btn-icon secret-btn"
                        onClick={() => copySecret(target.id, editSecret)}
                        title="Copy secret"
                        aria-label="Copy secret"
                      >
                        {copiedSecret === target.id ? (
                          <Check size={13} strokeWidth={2} />
                        ) : (
                          <Copy size={13} strokeWidth={2} />
                        )}
                      </button>
                    )}
                  </div>
                  <div className="panel-edit-actions">
                    <button
                      type="submit"
                      className="btn btn-sm btn-primary"
                      disabled={busy || !editName.trim() || !editURL.trim()}
                    >
                      Save
                    </button>
                    <button
                      type="button"
                      className="btn-text"
                      onClick={() => setEditingId(null)}
                    >
                      Cancel
                    </button>
                  </div>
                </form>
              ) : (
                <>
                  <div className="panel-target-top">
                    <span className="panel-target-name">
                      {target.secret && (
                        <Lock
                          size={11}
                          strokeWidth={2.2}
                          className="target-lock-icon"
                          aria-label="HMAC signing enabled"
                        />
                      )}
                      {target.name}
                    </span>
                    <div className="actions-inline">
                      <button
                        type="button"
                        className="btn-icon"
                        onClick={() => startEdit(target)}
                        aria-label={`Edit ${target.name}`}
                      >
                        <Pencil size={13} strokeWidth={2} />
                      </button>
                      {confirmDeleteId === target.id ? (
                        <>
                          <button
                            type="button"
                            className="btn-danger-solid"
                            onClick={() => {
                              onDelete(target.id)
                              setConfirmDeleteId(null)
                            }}
                            disabled={busy}
                          >
                            Del
                          </button>
                          <button
                            type="button"
                            className="btn-text"
                            onClick={() => setConfirmDeleteId(null)}
                          >
                            No
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          className="btn-icon btn-text-danger"
                          onClick={() => setConfirmDeleteId(target.id)}
                          aria-label={`Delete ${target.name}`}
                        >
                          <X size={14} strokeWidth={2} />
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="panel-target-url">{target.url}</div>
                </>
              )}
            </div>
          ))
        )}
      </div>
    </aside>
  )
}
