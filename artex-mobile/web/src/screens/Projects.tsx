import { useEffect, useState } from 'react'
import { createProject, listProjects, type Project } from '../lib/api'
import { formatDateTime } from '../lib/format'

export default function Projects({ onOpen }: { onOpen: (project: Project) => void }) {
  const [projects, setProjects] = useState<Project[]>([])
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    listProjects()
      .then(setProjects)
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false))
  }, [])

  async function add(e: React.FormEvent) {
    e.preventDefault()
    try {
      const project = await createProject(name.trim(), description.trim())
      setProjects([project, ...projects])
      setName('')
      setDescription('')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أعمل المشروع')
    }
  }

  return (
    <div className="screen">
      <h2>المشاريع</h2>
      {loading && <p className="muted">بجيب…</p>}
      {error && <p className="error">{error}</p>}

      <ul className="list">
        {projects.map((p) => (
          <li key={p.id}>
            <button className="row" onClick={() => onOpen(p)}>
              <span className="row-title">{p.name}</span>
              <span className="row-sub">{p.description || 'بدون وصف'}</span>
              <span className="row-meta">{formatDateTime(p.created_at)}</span>
            </button>
          </li>
        ))}
        {!loading && projects.length === 0 && <li className="muted">مفيش مشاريع لسه. اعمل واحد من تحت.</li>}
      </ul>

      <form onSubmit={add} className="card">
        <h3>مشروع جديد</h3>
        <label>
          الاسم
          <input value={name} onChange={(e) => setName(e.target.value)} required maxLength={80} />
        </label>
        <label>
          وصف
          <input value={description} onChange={(e) => setDescription(e.target.value)} maxLength={200} />
        </label>
        <button className="primary" disabled={!name.trim()}>إضافة</button>
      </form>
    </div>
  )
}
