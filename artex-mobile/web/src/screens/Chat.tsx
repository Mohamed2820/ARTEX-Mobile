import { useCallback, useEffect, useRef, useState } from 'react'
import {
  createThread,
  listMessages,
  listThreads,
  sendMessage,
  subscribeToThread,
  type ChatMessage,
  type Project,
  type Thread,
} from '../lib/api'
import { splitBlocks } from '../lib/format'

function Bubble({ m }: { m: ChatMessage }) {
  const mine = m.role === 'user'
  return (
    <div className={mine ? 'bubble mine' : 'bubble theirs'}>
      {splitBlocks(m.content).map((b, i) =>
        b.kind === 'code' ? (
          <pre key={i} dir="ltr"><code>{b.text}</code></pre>
        ) : (
          <p key={i}>{b.text}</p>
        ),
      )}
      {mine && m.reply_status === 'pending' && <span className="row-meta">في الانتظار…</span>}
      {mine && m.reply_status === 'working' && <span className="row-meta">ريمو بيرد…</span>}
      {mine && m.reply_status === 'failed' && <span className="row-meta error">فشل الرد</span>}
    </div>
  )
}

export default function Chat({ project, onBack }: { project: Project; onBack: () => void }) {
  const [threads, setThreads] = useState<Thread[]>([])
  const [threadId, setThreadId] = useState<string | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const endRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    listThreads(project.id).then(setThreads).catch((e) => setError(e.message))
  }, [project.id])

  const load = useCallback(() => {
    if (!threadId) return
    listMessages(threadId).then(setMessages).catch((e) => setError(e.message))
  }, [threadId])

  useEffect(() => {
    if (!threadId) return
    load()
    const unsub = subscribeToThread(threadId, load)
    const timer = setInterval(load, 6000) // fallback if realtime drops
    return () => {
      unsub()
      clearInterval(timer)
    }
  }, [threadId, load])

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [messages])

  async function send(e: React.FormEvent) {
    e.preventDefault()
    const content = text.trim()
    if (!content) return
    setBusy(true)
    setError('')
    try {
      let id = threadId
      if (!id) {
        const t = await createThread(project.id, content)
        setThreads((prev) => [t, ...prev])
        setThreadId(t.id)
        id = t.id
      }
      await sendMessage(id, content)
      setText('')
      listMessages(id).then(setMessages).catch(() => undefined)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أبعت')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="screen chat">
      <div className="project-head">
        <h2>المحادثة · {project.name}</h2>
        <button className="link" onClick={onBack}>رجوع</button>
      </div>
      <div className="thread-bar">
        <button className="link" onClick={() => { setThreadId(null); setMessages([]) }}>+ محادثة جديدة</button>
        {threads.length > 0 && (
          <select value={threadId ?? ''} onChange={(e) => setThreadId(e.target.value || null)}>
            <option value="">اختار محادثة</option>
            {threads.map((t) => <option key={t.id} value={t.id}>{t.title}</option>)}
          </select>
        )}
      </div>
      {error && <p className="error">{error}</p>}
      <div className="messages">
        {messages.map((m) => <Bubble key={m.id} m={m} />)}
        {messages.length === 0 && <p className="muted">اسأل أي حاجة. ريمو بيفتكر المهم في ذاكرة المشروع.</p>}
        <div ref={endRef} />
      </div>
      <form onSubmit={send} className="composer">
        <textarea value={text} onChange={(e) => setText(e.target.value)} rows={2} maxLength={20000} placeholder="اكتب رسالتك…" />
        <button className="primary" disabled={busy || !text.trim()}>إرسال</button>
      </form>
    </div>
  )
}
