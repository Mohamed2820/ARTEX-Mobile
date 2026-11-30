import { useCallback, useEffect, useState } from 'react'
import { createTask, listRemoAgents, listTasks, type Project, type RemoAgent, type Task } from '../lib/api'
import { buildPayload, formatDateTime, isActive, statusLabel } from '../lib/format'

export default function ProjectView({
  project,
  onOpenTask,
  onOpenMemory,
  onOpenChat,
}: {
  project: Project
  onOpenTask: (task: Task) => void
  onOpenMemory: () => void
  onOpenChat: () => void
}) {
  const [tasks, setTasks] = useState<Task[]>([])
  const [agents, setAgents] = useState<RemoAgent[]>([])
  const [title, setTitle] = useState('')
  const [goal, setGoal] = useState('')
  const [stepsText, setStepsText] = useState('')
  const [runner, setRunner] = useState<'cloud' | 'phone'>('cloud')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const refresh = useCallback(() => {
    listTasks(project.id).then(setTasks).catch((e) => setError(e.message))
    listRemoAgents().then(setAgents).catch(() => setAgents([]))
  }, [project.id])

  useEffect(() => {
    refresh()
    const timer = setInterval(refresh, 8000)
    return () => clearInterval(timer)
  }, [refresh])

  async function add(e: React.FormEvent) {
    e.preventDefault()
    setError('')
    const payload = buildPayload(stepsText)
    if (payload.steps.length === 0) {
      setError('اكتب خطوة واحدة على الأقل (كل سطر أمر)')
      return
    }
    setBusy(true)
    try {
      await createTask({ projectId: project.id, title: title.trim(), goal: goal.trim(), runner, steps: payload.steps })
      setTitle('')
      setGoal('')
      setStepsText('')
      refresh()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أعمل المهمة')
    } finally {
      setBusy(false)
    }
  }

  const online = agents.filter((a) => a.online)

  return (
    <div className="screen">
      <div className="project-head">
        <h2>{project.name}</h2>
        <button className="link" onClick={onOpenChat}>المحادثة</button>
        <button className="link" onClick={onOpenMemory}>الذاكرة</button>
      </div>

      <p className={online.length > 0 ? 'pill online' : 'pill offline'}>
        {online.length > 0 ? `ريمو متصل (${online.length})` : 'ريمو مش متصل دلوقتي — المهام هتستنى في الطابور'}
      </p>

      {error && <p className="error">{error}</p>}

      <h3>المهام</h3>
      <ul className="list">
        {tasks.map((t) => (
          <li key={t.id}>
            <button className="row" onClick={() => onOpenTask(t)}>
              <span className="row-title">
                {t.title} <span className={`badge ${t.status}`}>{statusLabel(t.status)}</span>
              </span>
              <span className="row-sub">{t.goal || 'بدون وصف'}</span>
              <span className="row-meta">
                {t.runner === 'cloud' ? 'Codespaces' : 'الهاتف'} · {formatDateTime(t.created_at)}
                {isActive(t.status) && ` · محاولة ${t.attempts}/${t.max_attempts}`}
              </span>
            </button>
          </li>
        ))}
        {tasks.length === 0 && <li className="muted">مفيش مهام لسه.</li>}
      </ul>

      <form onSubmit={add} className="card">
        <h3>مهمة جديدة</h3>
        <label>
          العنوان
          <input value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={120} />
        </label>
        <label>
          الهدف
          <input value={goal} onChange={(e) => setGoal(e.target.value)} maxLength={300} />
        </label>
        <label>
          الخطوات (كل سطر أمر. للأوامر اللي محتاجة حساب: @اسم-الconnector أمر، وهتستنى موافقتك على كل أمر)
          <textarea
            value={stepsText}
            onChange={(e) => setStepsText(e.target.value)}
            rows={4}
            placeholder={'echo مرحبا\nnpm test'}
            dir="ltr"
          />
        </label>
        <label>
          مكان التنفيذ
          <select value={runner} onChange={(e) => setRunner(e.target.value as 'cloud' | 'phone')}>
            <option value="cloud">Codespaces / Linux (ريميو)</option>
            <option value="phone">الهاتف</option>
          </select>
        </label>
        <button className="primary" disabled={busy || !title.trim()}>أضف المهمة</button>
      </form>
    </div>
  )
}
