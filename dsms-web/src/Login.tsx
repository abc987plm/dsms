import { useEffect, useState } from 'react'
import { authApi, clearAuth, getUserName, setToken, setUserName } from './api'
import { useBranding } from './contexts/BrandingContext'

// 登录页：宇宙玻璃态 + 渐变 logo + 紫粉渐变 CTA
export default function Login({ onSuccess, initialError = '' }: { onSuccess: () => void; initialError?: string }) {
  const { branding } = useBranding()
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [error, setError] = useState(initialError)
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    const onUnauthorized = () => setError('登录已过期，请重新登录')
    window.addEventListener('dsms:unauthorized', onUnauthorized)
    return () => window.removeEventListener('dsms:unauthorized', onUnauthorized)
  }, [])

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!username || !password) return
    setLoading(true)
    setError('')
    try {
      const resp = await authApi.login(username, password)
      if (resp.code !== 'SUCCESS' || !resp.data) {
        setError(resp.message || '登录失败')
        return
      }
      setToken(resp.data.access_token, resp.data.expires_in)
      setUserName(resp.data.user_info.user.username)
      window.dispatchEvent(new CustomEvent('dsms:login'))
      onSuccess()
    } catch (err) {
      setError((err as Error).message || '网络错误')
    } finally {
      setLoading(false)
    }
  }

  const logout = () => {
    clearAuth()
    window.location.reload()
  }

  // 已登录则直接进入
  if (getUserName()) {
    return (
      <div className="login-wrap">
        <div className="login-box">
          <div className="login-logo" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
              <path d="M12 2L2 7l10 5 10-5-10-5z"/><path d="M2 17l10 5 10-5"/><path d="M2 12l10 5 10-5"/>
            </svg>
          </div>
          <div className="login-title">{branding.platform_name}</div>
          <p style={{ color: 'var(--text-secondary)', fontSize: 14, position: 'relative', zIndex: 1 }}>
            已登录：{getUserName()}
          </p>
          <button className="btn-primary" onClick={onSuccess}>
            进入系统
          </button>
          <button className="btn-ghost" onClick={logout}>
            退出登录
          </button>
        </div>
      </div>
    )
  }

  return (
    <div className="login-wrap">
      <form className="login-box" onSubmit={submit}>
        <div className="login-logo" aria-hidden="true">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
            <path d="M12 2L2 7l10 5 10-5-10-5z"/><path d="M2 17l10 5 10-5"/><path d="M2 12l10 5 10-5"/>
          </svg>
        </div>
        <div className="login-title">{branding.platform_name}</div>
        <div className="login-sub">{branding.login_description}</div>
        <input
          className="login-input"
          placeholder="用户名"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
        />
        <input
          className="login-input"
          type="password"
          placeholder="密码"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        {error && <div className="login-error">{error}</div>}
        <button className="btn-primary" type="submit" disabled={loading}>
          {loading ? '登录中…' : '登录'}
        </button>
      </form>
    </div>
  )
}
