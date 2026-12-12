import { useState } from 'react'
import { Pencil, Plus, X } from 'lucide-react'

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

  const [editingId, setEditingId] = useState(null)
  const [editName, setEditName] = useState('')
  const [editURL, setEditURL] = useState('')
  const [confirmDeleteId, setConfirmDeleteId] = useState(null)

  async function submitCreate(e) {
    e.preventDefault()
    const name = newName.trim()
    const url = newURL.trim()
    if (!name || !url) return
    const ok = await onCreate(name, url)
    if (ok) {
      setNewName('')
      setNewURL('')
      setShowCreate(false)
    }
  }

  function startEdit(target) {
    setEditingId(target.id)
    setEditName(target.name)
    setEditURL(target.url)
    setConfirmDeleteId(null)
  }

  async function submitEdit(e, id) {
    e.preventDefault()
    const name = editName.trim()
    const url = editURL.trim()
    if (!name || !url) return
    const ok = await onUpdate(id, name, url)
    if (ok) {
      setEditingId(null)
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
                    <span className="panel-target-name">{target.name}</span>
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
