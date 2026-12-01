import { useCallback, useEffect, useRef, useState } from 'react'
import {
  createThread,
  listMessages,
  listThreads,
  sendMessage,
  subscribeToThread,
  type Attachment,
  type ChatMessage,
  type Project,
  type Thread,
} from '../lib/api'
import { splitBlocks } from '../lib/format'
import { canSpeak, fileBlock, isTextFile, readPdfText, readTextFile, shrinkImage, videoContactSheet, speak, speechRecognitionCtor, stopSpeaking } from '../lib/media'

function Bubble({ m }: { m: ChatMessage }) {
  const mine = m.role === 'user'
  return (
    <div className={mine ? 'bubble mine' : 'bubble theirs'}>
      {(m.attachments ?? []).map((a, i) => (
        <img key={i} className="chat-img" src={a.dataUrl} alt={a.name} />
      ))}
      {splitBlocks(m.content).map((b, i) =>
        b.kind === 'code' ? (
          <pre key={i} dir="ltr"><code>{b.text}</code></pre>
        ) : (
          <p key={i}>{b.text}</p>
        ),
      )}
      {mine && m.reply_status === 'pending' && <span className="row-meta">في الانتظار…</span>}
      {mine && m.reply_status === 'working' && <span className="row-meta">ريمو بيكتب…</span>}
      {mine && m.reply_status === 'failed' && <span className="row-meta error">فشل الرد</span>}
    </div>
  )
}

export type Nav = 'tasks' | 'memory' | 'connectors'

export default function Chat({ project, onNav, onSignOut }: { project: Project; onNav: (n: Nav) => void; onSignOut: () => void }) {
  const [threads, setThreads] = useState<Thread[]>([])
  const [threadId, setThreadId] = useState<string | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [text, setText] = useState('')
  const [images, setImages] = useState<Attachment[]>([])
  const [files, setFiles] = useState<{ name: string; text: string }[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [menu, setMenu] = useState(false)
  const [listening, setListening] = useState(false)
  const [voiceOut, setVoiceOut] = useState(() => localStorage.getItem('artex_voice_out') === '1')
  const endRef = useRef<HTMLDivElement>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  const stickRef = useRef(true) // true while the reader is at the bottom
  const progRef = useRef(false) // true while our own scroll-to-end is running
  const lastSigRef = useRef('')
  const fileRef = useRef<HTMLInputElement>(null)
  const recRef = useRef<{ stop(): void } | null>(null)
  const spokenRef = useRef<string | null>(null)
  const primedRef = useRef(false)

  const refreshThreads = useCallback(() => {
    listThreads(project.id).then(setThreads).catch((e) => setError(e.message))
  }, [project.id])
  useEffect(refreshThreads, [refreshThreads])

  const load = useCallback(() => {
    if (!threadId) return
    listMessages(threadId).then(setMessages).catch((e) => setError(e.message))
  }, [threadId])

  useEffect(() => {
    if (!threadId) return
    primedRef.current = false
    load()
    const unsub = subscribeToThread(threadId, load)
    const timer = setInterval(load, 3000)
    return () => {
      unsub()
      clearInterval(timer)
    }
  }, [threadId, load])

  useEffect(() => {
    // Follow new text only when the reader is already at the bottom and something
    // actually changed. The list is re-fetched every 3 seconds; scrolling on each
    // fetch threw the reader back to the end whenever they scrolled up.
    const tail = messages[messages.length - 1]
    const sig = tail ? `${messages.length}:${tail.id}:${tail.content.length}:${tail.reply_status ?? ''}` : ''
    const changed = sig !== lastSigRef.current
    lastSigRef.current = sig
    const box = scrollRef.current
    if (changed && stickRef.current && box) {
      progRef.current = true
      box.scrollTop = box.scrollHeight
      requestAnimationFrame(() => { progRef.current = false })
    }
    // read a finished assistant reply aloud (only replies that arrive after the screen opened)
    const last = messages[messages.length - 1]
    if (!last) return
    if (!primedRef.current) {
      primedRef.current = true
      spokenRef.current = last.id
      return
    }
    const prev = messages[messages.length - 2]
    if (voiceOut && last.role === 'assistant' && prev?.reply_status === 'done' && spokenRef.current !== last.id && last.content !== '…') {
      spokenRef.current = last.id
      speak(last.content)
    }
  }, [messages, voiceOut])

  function toggleVoiceOut() {
    const next = !voiceOut
    setVoiceOut(next)
    localStorage.setItem('artex_voice_out', next ? '1' : '0')
    if (!next) stopSpeaking()
  }

  async function onPick(e: React.ChangeEvent<HTMLInputElement>) {
    const picked = Array.from(e.target.files ?? [])
    e.target.value = ''
    setError('')
    for (const f of picked) {
      try {
        if (f.type.startsWith('image/')) {
          if (images.length >= 4) throw new Error('الحد الأقصى 4 صور')
          const a = await shrinkImage(f)
          setImages((p) => [...p, a])
        } else if (f.type.startsWith('video/')) {
          if (images.length >= 4) throw new Error('الحد الأقصى 4 صور')
          const a = await videoContactSheet(f)
          setImages((p) => [...p, a])
        } else if (f.type === 'application/pdf' || /\.pdf$/i.test(f.name)) {
          const t = await readPdfText(f)
          setFiles((p) => [...p, { name: f.name, text: t }])
        } else if (isTextFile(f)) {
          const t = await readTextFile(f)
          setFiles((p) => [...p, { name: f.name, text: t }])
        } else {
          throw new Error(`نوع الملف ${f.name} مش مدعوم لسه (بدعم الصور والفيديو وPDF وملفات النص والكود)`)
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : 'مشكلة في الملف')
      }
    }
  }

  function toggleMic() {
    if (listening) {
      recRef.current?.stop()
      return
    }
    const Ctor = speechRecognitionCtor()
    if (!Ctor) {
      setError('المتصفح ده مش بيدعم الإدخال الصوتي. جرّب Chrome على الموبايل.')
      return
    }
    const r = new Ctor()
    r.lang = 'ar-EG'
    r.interimResults = false
    r.continuous = false
    r.onresult = (ev: any) => {
      const said = Array.from(ev.results as ArrayLike<any>).map((x) => x[0].transcript).join(' ')
      setText((t) => (t ? t + ' ' : '') + said)
    }
    r.onerror = (ev: any) => setError('الميكروفون: ' + (ev?.error ?? 'خطأ'))
    r.onend = () => setListening(false)
    recRef.current = r
    setListening(true)
    r.start()
  }

  async function send(e: React.FormEvent) {
    e.preventDefault()
    let content = text.trim()
    for (const f of files) content += (content ? '\n\n' : '') + fileBlock(f.name, f.text)
    if (!content && images.length === 0) return
    if (!content) content = 'شوف الصورة'
    setBusy(true)
    setError('')
    try {
      let id = threadId
      if (!id) {
        const t = await createThread(project.id, text.trim() || content)
        setThreads((prev) => [t, ...prev])
        setThreadId(t.id)
        id = t.id
      }
      stickRef.current = true
      await sendMessage(id, content.slice(0, 20000), images)
      setText('')
      setImages([])
      setFiles([])
      listMessages(id).then(setMessages).catch(() => undefined)
      refreshThreads()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'مش قادر أبعت')
    } finally {
      setBusy(false)
    }
  }

  function onKey(e: React.KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === 'Enter' && !e.shiftKey && window.matchMedia('(min-width: 700px)').matches) {
      e.preventDefault()
      e.currentTarget.form?.requestSubmit()
    }
  }

  function openThread(id: string | null) {
    stickRef.current = true
    lastSigRef.current = ''
    setThreadId(id)
    setMessages([])
    setMenu(false)
  }

  const canSend = !busy && (text.trim() !== '' || images.length > 0 || files.length > 0)

  return (
    <div className="gpt">
      <header className="gpt-bar">
        <button className="icon" aria-label="القائمة" onClick={() => setMenu(true)}>☰</button>
        <strong>ARTEX</strong>
        <span className="gpt-bar-actions">
          {canSpeak() && (
            <button className={voiceOut ? 'icon on' : 'icon'} aria-label="الرد صوت" title="قراءة الردود بصوت" onClick={toggleVoiceOut}>🔊</button>
          )}
          <button className="icon" aria-label="محادثة جديدة" onClick={() => openThread(null)}>✎</button>
        </span>
      </header>

      {menu && (
        <div className="drawer-wrap" onClick={() => setMenu(false)}>
          <nav className="drawer" onClick={(e) => e.stopPropagation()}>
            <button className="primary" onClick={() => openThread(null)}>+ محادثة جديدة</button>
            <div className="drawer-list">
              {threads.map((t) => (
                <button key={t.id} className={t.id === threadId ? 'drawer-item active' : 'drawer-item'} onClick={() => openThread(t.id)}>{t.title}</button>
              ))}
              {threads.length === 0 && <p className="muted">مفيش محادثات لسه</p>}
            </div>
            <div className="drawer-foot">
              <button className="link" onClick={() => { setMenu(false); onNav('tasks') }}>المهام والمشاريع</button>
              <button className="link" onClick={() => { setMenu(false); onNav('memory') }}>الذاكرة</button>
              <button className="link" onClick={() => { setMenu(false); onNav('connectors') }}>الخزنة (الموصلات)</button>
              <button className="link" onClick={onSignOut}>خروج</button>
            </div>
          </nav>
        </div>
      )}

      <div
        className="gpt-messages"
        ref={scrollRef}
        onScroll={(e) => {
          const el = e.currentTarget
          if (progRef.current) return
          stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80
        }}
      >
        {messages.map((m) => <Bubble key={m.id} m={m} />)}
        {messages.length === 0 && (
          <div className="gpt-empty">
            <h2>أهلاً يا حمو</h2>
            <p className="muted">اكتب أي حاجة، أو ابعت صورة أو ملف، أو اضغط الميكروفون وكلمني. ريمو بيفتكر المهم.</p>
          </div>
        )}
        <div ref={endRef} />
      </div>

      {error && <p className="error gpt-error">{error}</p>}
      {(images.length > 0 || files.length > 0) && (
        <div className="chips">
          {images.map((a, i) => (
            <span key={i} className="chip"><img src={a.dataUrl} alt="" /> <button className="link" onClick={() => setImages((p) => p.filter((_, j) => j !== i))}>✕</button></span>
          ))}
          {files.map((f, i) => (
            <span key={i} className="chip">📎 {f.name} <button className="link" onClick={() => setFiles((p) => p.filter((_, j) => j !== i))}>✕</button></span>
          ))}
        </div>
      )}
      <form onSubmit={send} className="gpt-composer">
        <input ref={fileRef} type="file" hidden multiple accept="image/*,video/*,application/pdf,.pdf,text/*,.md,.json,.csv,.py,.js,.ts,.tsx,.go,.sql,.yaml,.yml,.log" onChange={onPick} />
        <button type="button" className="icon" aria-label="إرفاق" onClick={() => fileRef.current?.click()}>＋</button>
        <textarea value={text} onChange={(e) => setText(e.target.value)} onKeyDown={onKey} rows={1} maxLength={20000} placeholder="اكتب رسالتك…" />
        <button type="button" className={listening ? 'icon on' : 'icon'} aria-label="ميكروفون" onClick={toggleMic}>🎤</button>
        <button className="send" disabled={!canSend} aria-label="إرسال">➤</button>
      </form>
    </div>
  )
}