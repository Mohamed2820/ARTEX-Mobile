import { useCallback, useEffect, useState } from 'react'
import { cancelTask, getTask, lastCheckpointStep, listEvents, subscribeToTask, type Task } from '../lib/api'
import { eventTone, formatDateTime, formatDuration, isActive, mergeEvents, statusLabel, stepProgress, type EventRow } from '../lib/format'

export default function TaskView({ taskId, onBack }: { taskId: string; onBack: () => void }) {
  const [task, setTask] = useState<Task | null>(null)
  const [events, setEvents] = useState<EventRow[]>([])
  const [checkpointStep, setCheckpointStep] = useState(0)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    try {
      const [t, ev, cp] = await Promise.all([getTask(taskId), listEvents(taskId), lastCheckpointStep(taskId)])
      setTask(t)
      setEvents((prev) => mergeEvents(prev, ev))
      setCheckpointStep(cp)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أجيب المهمة')
    }
  }, [taskId])

  useEffect(() => {
    refresh()
    const unsubscribe = subscribeToTask(taskId, () => {
      void refresh()
    })
    return unsubscribe
  }, [taskId, refresh])

  if (!task) {
    return (
      <div className="screen">
        <button className="link" onClick={onBack}>رجوع</button>
        {error ? <p className="error">{error}</p> : <p className="muted">بجيب المهمة…</p>}
      </div>
    )
  }

  const totalSteps = task.payload?.steps?.length ?? 0
  const progress = stepProgress(totalSteps, checkpointStep)
  const duration = task.started_at && task.finished_at
    ? (new Date(task.finished_at).getTime() - new Date(task.started_at).getTime()) / 1000
    : null

  return (
    <div className="screen">
      <button className="link" onClick={onBack}>رجوع</button>
      <h2>{task.title}</h2>
      <p className="muted">{task.goal || 'بدون وصف'}</p>

      <div className="status-row">
        <span className={`badge ${task.status}`}>{statusLabel(task.status)}</span>
        <span className="muted">محاولة {task.attempts}/{task.max_attempts}</span>
        {duration != null && <span className="muted">مدة {formatDuration(duration)}</span>}
      </div>

      <div className="progress" aria-label={`تقدم ${progress.percent}%`}>
        <div style={{ width: `${progress.percent}%` }} />
      </div>
      <p className="muted">
        {progress.done} من {progress.total} خطوة · بدأت {formatDateTime(task.started_at)}
      </p>

      {isActive(task.status) && (
        <button className="danger" onClick={() => cancelTask(task.id).then(refresh)}>إلغاء المهمة</button>
      )}

      {task.result && Object.keys(task.result).length > 0 && (
        <pre className="result" dir="ltr">{JSON.stringify(task.result, null, 2)}</pre>
      )}

      <h3>سجل التنفيذ</h3>
      <ol className="events">
        {events.map((e) => (
          <li key={e.seq} className={`event ${eventTone(e.kind)}`}>
            <span className="seq">{e.seq}</span>
            <span className="kind">{e.kind}</span>
            <span className="content" dir="auto">{e.content}</span>
          </li>
        ))}
        {events.length === 0 && <li className="muted">لسه مفيش أحداث.</li>}
      </ol>
    </div>
  )
}
