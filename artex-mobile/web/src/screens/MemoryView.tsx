import { useEffect, useState } from 'react'
import { addMemory, listMemory, type MemoryEntry, type Project } from '../lib/api'
import { formatDateTime } from '../lib/format'

export default function MemoryView({ project, onBack }: { project: Project; onBack: () => void }) {
  const [entries, setEntries] = useState<MemoryEntry[]>([])
  const [key, setKey] = useState('')
  const [text, setText] = useState('')
  const [error, setError] = useState('')

  function refresh() {
    listMemory(project.id).then(setEntries).catch((e) => setError(e.message))
  }

  useEffect(refresh, [project.id])

  async function save(e: React.FormEvent) {
    e.preventDefault()
    try {
      await addMemory(project.id, key.trim(), text.trim())
      setKey('')
      setText('')
      refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أحفظ')
    }
  }

  return (
    <div className="screen">
      <button className="link" onClick={onBack}>رجوع</button>
      <h2>ذاكرة المشروع</h2>
      <p className="muted">كل اللي بيتحفظ هنا ريمو والمحرك بيقروا منه في المهام الجاية.</p>
      {error && <p className="error">{error}</p>}

      <ul className="list">
        {entries.map((m) => (
          <li key={m.id} className="card">
            <strong>{m.key}</strong>
            <p>{String((m.value as { text?: string })?.text ?? JSON.stringify(m.value))}</p>
            <span className="row-meta">{formatDateTime(m.updated_at)}</span>
          </li>
        ))}
        {entries.length === 0 && <li className="muted">الذاكرة فاضية.</li>}
      </ul>

      <form onSubmit={save} className="card">
        <h3>أضف ملاحظة</h3>
        <label>
          المفتاح
          <input value={key} onChange={(e) => setKey(e.target.value)} required maxLength={80} />
        </label>
        <label>
          المحتوى
          <textarea value={text} onChange={(e) => setText(e.target.value)} rows={3} required />
        </label>
        <button className="primary" disabled={!key.trim() || !text.trim()}>حفظ</button>
      </form>
    </div>
  )
}
