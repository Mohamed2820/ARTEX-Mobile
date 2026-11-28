import { useState } from 'react'
import { supabase, isConfigured } from '../lib/supabase'

export default function Auth() {
  const [mode, setMode] = useState<'in' | 'up'>('in')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    try {
      if (mode === 'in') {
        const { error } = await supabase.auth.signInWithPassword({ email, password })
        if (error) throw error
      } else {
        const { data, error } = await supabase.auth.signUp({ email, password })
        if (error) throw error
        if (!data.session) setNotice('اتعمل الحساب. لو Supabase طلب تأكيد الإيميل، أكّده وبعدها سجّل الدخول.')
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'حصل خطأ')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth">
      <div className="brand">
        <div className="logo" aria-hidden>◆</div>
        <h1>ARTEX-Mobile</h1>
        <p className="muted">لوحة التحكم · ريمو جاهز ينفذ مهامك</p>
      </div>

      {!isConfigured && (
        <p className="warn">محتاج إعداد المشروع: حط VITE_SUPABASE_URL و VITE_SUPABASE_ANON_KEY في .env</p>
      )}

      <form onSubmit={submit} className="card">
        <label>
          الإيميل
          <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="email" />
        </label>
        <label>
          الباسورد
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            minLength={6}
            autoComplete={mode === 'in' ? 'current-password' : 'new-password'}
          />
        </label>
        <button className="primary" disabled={busy || !isConfigured}>
          {busy ? 'لحظة…' : mode === 'in' ? 'دخول' : 'إنشاء حساب'}
        </button>
        {error && <p className="error">{error}</p>}
        {notice && <p className="notice">{notice}</p>}
      </form>

      <button className="link" onClick={() => setMode(mode === 'in' ? 'up' : 'in')}>
        {mode === 'in' ? 'معنديش حساب — أعمل واحد' : 'عندي حساب — دخول'}
      </button>
    </div>
  )
}
