import { useState } from 'react'
import { api } from './api'

export default function LoginPage({ onSuccess }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')

  async function handleSubmit(e) {
    e.preventDefault()
    const u = username.trim()
    if (!u || !password) return

    setSubmitting(true)
    setError('')
    try {
      await api.login(u, password)
      setPassword('')
      onSuccess()
    } catch (err) {
      setError(err.message || 'Invalid credentials')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="login-shell">
      <form className="login-card" onSubmit={handleSubmit}>
        <div className="login-brand">
          <img src="/favicon.svg" alt="" className="login-logo" />
          <h1 className="login-title">hux</h1>
        </div>

        {error && (
          <div className="error-bar login-error" role="alert">
            <span>{error}</span>
          </div>
        )}

        <label className="login-field">
          <span className="login-label">Username</span>
          <input
            type="text"
            className="input"
            autoComplete="username"
            placeholder="admin"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoFocus
          />
        </label>

        <label className="login-field">
          <span className="login-label">Password</span>
          <input
            type="password"
            className="input"
            autoComplete="current-password"
            placeholder="••••••••"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>

        <button
          type="submit"
          className="btn btn-primary btn-full login-submit"
          disabled={submitting || !username.trim() || !password}
        >
          {submitting ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
    </div>
  )
}
