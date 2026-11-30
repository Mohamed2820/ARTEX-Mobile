import { useCallback, useEffect, useState } from 'react'
import {
  createConnector,
  decideRequest,
  deleteConnector,
  listAudit,
  listConnectors,
  listPendingRequests,
  setConnectorEnabled,
  type AuditRow,
  type Connector,
  type ConnectorRequest,
} from '../lib/api'
import { formatDateTime } from '../lib/format'

const EVENT_LABEL: Record<string, string> = {
  requested: 'طلب استخدام',
  approved: 'وافقت',
  denied: 'رفضت',
  used: 'اتستخدم',
}

export default function Connectors({ onBack }: { onBack: () => void }) {
  const [items, setItems] = useState<Connector[]>([])
  const [pending, setPending] = useState<ConnectorRequest[]>([])
  const [audit, setAudit] = useState<AuditRow[]>([])
  const [name, setName] = useState('')
  const [provider, setProvider] = useState('')
  const [secretRef, setSecretRef] = useState('CONNECTOR_')
  const [scopes, setScopes] = useState('')
  const [error, setError] = useState('')

  const refresh = useCallback(() => {
    listConnectors().then(setItems).catch((e) => setError(e.message))
    listPendingRequests().then(setPending).catch(() => setPending([]))
    listAudit().then(setAudit).catch(() => setAudit([]))
  }, [])

  useEffect(() => {
    refresh()
    const t = setInterval(refresh, 4000)
    return () => clearInterval(t)
  }, [refresh])

  const nameOf = (id: string) => items.find((c) => c.id === id)?.name ?? 'connector'

  async function add(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    try {
      await createConnector({
        name: name.trim(),
        provider: provider.trim(),
        secretRef: secretRef.trim(),
        scopes: scopes.split(',').map((s) => s.trim()).filter(Boolean),
      })
      setName('')
      setProvider('')
      setSecretRef('CONNECTOR_')
      setScopes('')
      refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أضيف')
    }
  }

  async function decide(id: string, approve: boolean) {
    try {
      await decideRequest(id, approve)
      refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أسجل القرار')
    }
  }

  return (
    <div className="screen">
      <div className="project-head">
        <h2>الخزنة (Connectors)</h2>
        <button className="link" onClick={onBack}>رجوع</button>
      </div>
      <p className="muted">
        كل connector اسم لحساب محدد. القيمة السرية مش بتتخزن هنا ولا بتدخل المتصفح: بتتحط كـ Codespaces secret على ريمو،
        وكل استخدام بيستنى موافقتك الصريحة على الأمر نفسه.
      </p>
      {error && <p className="error">{error}</p>}

      <h3>طلبات مستنية موافقتك</h3>
      <ul className="list">
        {pending.map((r) => (
          <li key={r.id} className="card">
            <strong>{nameOf(r.connector_id)}</strong>
            <pre dir="ltr"><code>{r.action}</code></pre>
            <span className="row-meta">ينتهي {formatDateTime(r.expires_at)}</span>
            <div className="actions">
              <button className="primary" onClick={() => decide(r.id, true)}>أوافق (مرة واحدة)</button>
              <button className="link" onClick={() => decide(r.id, false)}>أرفض</button>
            </div>
          </li>
        ))}
        {pending.length === 0 && <li className="muted">مفيش طلبات.</li>}
      </ul>

      <h3>الحسابات</h3>
      <ul className="list">
        {items.map((c) => (
          <li key={c.id} className="card">
            <strong>{c.name}</strong> {c.provider && <span className="muted">({c.provider})</span>}
            <div className="row-meta" dir="ltr">{c.secret_ref}{c.scopes.length > 0 && ` · ${c.scopes.join(', ')}`}</div>
            <div className="actions">
              <button className="link" onClick={() => setConnectorEnabled(c.id, !c.enabled).then(refresh)}>
                {c.enabled ? 'وقّف' : 'فعّل'}
              </button>
              <button className="link" onClick={() => deleteConnector(c.id).then(refresh)}>احذف</button>
            </div>
          </li>
        ))}
        {items.length === 0 && <li className="muted">مفيش حسابات متضافة.</li>}
      </ul>

      <form onSubmit={add} className="card">
        <h3>إضافة connector</h3>
        <label>الاسم (حساب محدد)
          <input value={name} onChange={(e) => setName(e.target.value)} required maxLength={60} placeholder="github-main" />
        </label>
        <label>الخدمة
          <input value={provider} onChange={(e) => setProvider(e.target.value)} maxLength={60} placeholder="GitHub" />
        </label>
        <label>اسم Codespaces secret
          <input value={secretRef} onChange={(e) => setSecretRef(e.target.value.toUpperCase())} required dir="ltr" />
        </label>
        <label>الصلاحيات (اختياري، مفصولة بفاصلة)
          <input value={scopes} onChange={(e) => setScopes(e.target.value)} placeholder="repo:read" />
        </label>
        <button className="primary" disabled={!name.trim()}>أضف</button>
      </form>

      <h3>سجل الاستخدام</h3>
      <ul className="list">
        {audit.map((a) => (
          <li key={a.id} className="row-meta">
            {formatDateTime(a.at)} · {EVENT_LABEL[a.event] ?? a.event} {a.detail && `· ${a.detail}`}
          </li>
        ))}
        {audit.length === 0 && <li className="muted">فاضي.</li>}
      </ul>
    </div>
  )
}
