import { useEffect, useState } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import Login from './Login'
import Dashboard from './Dashboard'
import AdminLayout from './components/AdminLayout'
import ServersPage from './pages/ServersPage'
import TasksPage from './pages/TasksPage'
import PackagesPage from './pages/PackagesPage'
import RolesPage from './pages/RolesPage'
import UsersPage from './pages/UsersPage'
import AuditPage from './pages/AuditPage'
import ConfigsPage from './pages/ConfigsPage'
import BrandingPage from './pages/BrandingPage'
import BatchInstallPage from './pages/BatchInstallPage'
import { clearAuth, getExpiresAt, getToken } from './api'

// 登录守卫：未认证时渲染登录页，认证后渲染目标页面
// - 任意 API 返回 401（token 失效/被吊销）→ 立即退出到登录页
// - 到达登录超时时间（expires_in）→ 主动退出到登录页，无需等接口失败
function RequireAuth({ children }: { children: React.ReactNode }) {
  const [authed, setAuthed] = useState(!!getToken())
  const [expired, setExpired] = useState(false)

  useEffect(() => {
    if (!authed) return
    const logout = () => {
      clearAuth()
      setExpired(true)
      setAuthed(false)
    }
    // 401 被动触发（api.ts 已 clearAuth 并派发事件）
    window.addEventListener('dsms:unauthorized', logout)
    // 登录超时主动触发
    let timer: number | undefined
    const expiresAt = getExpiresAt()
    if (expiresAt) {
      const delay = expiresAt - Date.now()
      if (delay <= 0) logout()
      else timer = window.setTimeout(logout, delay)
    }
    return () => {
      window.removeEventListener('dsms:unauthorized', logout)
      if (timer) window.clearTimeout(timer)
    }
  }, [authed])

  if (!authed) return <Login onSuccess={() => { setExpired(false); setAuthed(true) }} initialError={expired ? '登录已过期，请重新登录' : ''} />
  return <>{children}</>
}

export default function App() {
  return (
    <Routes>
      <Route
        path="/"
        element={
          <RequireAuth>
            <Dashboard />
          </RequireAuth>
        }
      />
      <Route
        path="/admin"
        element={
          <RequireAuth>
            <AdminLayout />
          </RequireAuth>
        }
      >
        <Route index element={<Navigate to="/admin/servers" replace />} />
        <Route path="servers" element={<ServersPage />} />
        <Route path="tasks" element={<TasksPage />} />
        <Route path="packages" element={<PackagesPage />} />
        <Route path="installs" element={<BatchInstallPage />} />
        <Route path="roles" element={<RolesPage />} />
        <Route path="users" element={<UsersPage />} />
        <Route path="audit" element={<AuditPage />} />
        <Route path="configs" element={<ConfigsPage />} />
        <Route path="configs/branding" element={<BrandingPage />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
