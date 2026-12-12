import { X } from "lucide-react";
import { useState } from "react";

const NODE_HEIGHT = 52;
const NODE_GAP = 10;
const SVG_WIDTH = 160;

export default function PipeDiagram({
  pipe,
  connections,
  targetsById,
  busy,
  copied,
  onRename,
  onDelete,
  onConnect,
  onDisconnect,
  onCopyURL,
}) {
  const [editing, setEditing] = useState(false);
  const [nameDraft, setNameDraft] = useState(pipe.name || "");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [dragOver, setDragOver] = useState(false);

  const pipeURL = `${window.location.origin}/in/${pipe.slug}`;
  const count = connections.length;
  const svgHeight =
    count > 0 ? count * NODE_HEIGHT + (count - 1) * NODE_GAP : NODE_HEIGHT;
  const startY = svgHeight / 2;

  async function commitRename() {
    const trimmed = nameDraft.trim();
    if (!trimmed || trimmed === (pipe.name || "")) {
      setEditing(false);
      return;
    }
    const ok = await onRename(pipe.id, trimmed);
    if (ok) {
      setEditing(false);
    }
  }

  function handleRenameSubmit(e) {
    e.preventDefault();
    commitRename();
  }

  function handleRenameKeyDown(e) {
    if (e.key === "Escape") {
      setNameDraft(pipe.name || "");
      setEditing(false);
    }
  }

  function handleDragOver(e) {
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
    if (!dragOver) setDragOver(true);
  }

  function handleDragLeave(e) {
    if (!e.currentTarget.contains(e.relatedTarget)) {
      setDragOver(false);
    }
  }

  function handleDrop(e) {
    e.preventDefault();
    setDragOver(false);
    const targetId = e.dataTransfer.getData("text/plain");
    if (!targetId) return;
    const alreadyConnected = connections.some((c) => c.target_id === targetId);
    if (!alreadyConnected) {
      onConnect(pipe.id, targetId);
    }
  }

  return (
    <section
      className="pipe-block"
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
    >
      <div className="pipe-diagram">
        {/* Left: Pipe endpoint node */}
        <div className="pipe-right">
          <div className="endpoint-node">
            <div className="endpoint-node-top">
              {editing ? (
                <form
                  className="pipe-rename-form"
                  onSubmit={handleRenameSubmit}
                >
                  <input
                    className="input"
                    value={nameDraft}
                    onChange={(e) => setNameDraft(e.target.value)}
                    onBlur={commitRename}
                    onKeyDown={handleRenameKeyDown}
                    disabled={busy}
                    autoFocus
                  />
                </form>
              ) : (
                <button
                  type="button"
                  className="endpoint-name-btn"
                  onClick={() => {
                    setNameDraft(pipe.name || "");
                    setEditing(true);
                    setConfirmDelete(false);
                  }}
                  title="Click to rename"
                >
                  {pipe.name || "Untitled"}
                </button>
              )}

              <div className="pip-actions-inline">
                {confirmDelete ? (
                  <>
                    <button
                      type="button"
                      className="btn-danger-solid"
                      onClick={() => onDelete(pipe.id)}
                      disabled={busy}
                    >
                      Delete
                    </button>
                    <button
                      type="button"
                      className="btn-text"
                      onClick={() => setConfirmDelete(false)}
                    >
                      Cancel
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    className="btn-text-danger btn-icon"
                    onClick={() => setConfirmDelete(true)}
                    aria-label={`Delete ${pipe.name || "pipe"}`}
                  >
                    <X size={14} strokeWidth={2} />
                  </button>
                )}
              </div>
            </div>

            <div className="endpoint-url-row">
              <span className="endpoint-url-text">{pipeURL}</span>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => onCopyURL(pipe)}
              >
                {copied ? "Copied" : "Copy"}
              </button>
            </div>
          </div>
        </div>

        {/* Middle: smooth fanning curved SVG pipes with right-pointing arrows */}
        <div className="pipe-curves" aria-hidden="true">
          <svg
            className="pipe-svg"
            viewBox={`0 0 ${SVG_WIDTH} ${svgHeight}`}
            width={SVG_WIDTH}
            height={svgHeight}
          >
            {count === 0 ? (
              <path
                className="curve-empty"
                d={`M 0 ${startY} L ${SVG_WIDTH} ${startY}`}
              />
            ) : (
              <>
                {connections.map((conn, i) => {
                  const targetY =
                    i * (NODE_HEIGHT + NODE_GAP) + NODE_HEIGHT / 2;
                  const d = `M 0 ${startY} C ${SVG_WIDTH * 0.52} ${startY}, ${SVG_WIDTH * 0.48} ${targetY}, ${SVG_WIDTH - 8} ${targetY}`;
                  const tubeD = `M 4 ${startY} C ${SVG_WIDTH * 0.52} ${startY}, ${SVG_WIDTH * 0.48} ${targetY}, ${SVG_WIDTH - 12} ${targetY}`;
                  return (
                    <g key={conn.id}>
                      <path className="curve-tube" d={tubeD} />
                      <path className="curve-line" d={d} />
                    </g>
                  );
                })}
                {connections.map((conn, i) => {
                  const targetY =
                    i * (NODE_HEIGHT + NODE_GAP) + NODE_HEIGHT / 2;
                  const arrow = `M ${SVG_WIDTH + 2} ${targetY} L ${SVG_WIDTH - 10} ${targetY - 4.5} L ${SVG_WIDTH - 7.6} ${targetY} L ${SVG_WIDTH - 10} ${targetY + 4.5} Z`;
                  return (
                    <path
                      key={`arrow-${conn.id}`}
                      className="curve-arrow"
                      d={arrow}
                    />
                  );
                })}
                <circle className="curve-port" cx={0} cy={startY} r={4.5} />
              </>
            )}
          </svg>
        </div>

        {/* Right: targets drop zone */}
        <div
          className={`pipe-left ${count === 0 ? "pipe-left-empty" : ""} ${dragOver ? "pipe-left-drop" : ""}`}
        >
          {count > 0 ? (
            <div className="target-nodes-stack">
              {connections.map((conn) => {
                const target = targetsById.get(conn.target_id);
                const fullURL = target?.url || "";
                return (
                  <div key={conn.id} className="target-node">
                    <div className="target-node-meta">
                      <span className="target-node-name">
                        {target?.name || conn.target_id}
                      </span>
                      <span className="target-node-url">{fullURL}</span>
                    </div>
                    <button
                      type="button"
                      className="btn-text-danger btn-icon"
                      onClick={() => onDisconnect(conn.id)}
                      disabled={busy}
                      aria-label={`Disconnect ${target?.name || "target"}`}
                    >
                      <X size={14} strokeWidth={2} />
                    </button>
                  </div>
                );
              })}
            </div>
          ) : (
            <div className="target-drop-placeholder">Drop targets here</div>
          )}
        </div>
      </div>
    </section>
  );
}
