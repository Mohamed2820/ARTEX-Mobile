// Browser-only helpers for the chat composer: file reading, image shrinking,
// voice input (Web Speech API) and voice output (speechSynthesis). All free,
// no server involved. Voice support depends on the phone's browser.
import type { Attachment } from './api'

export const MAX_TEXT_FILE = 100 * 1024
const TEXT_EXT = /\.(txt|md|csv|json|js|ts|tsx|jsx|py|go|java|c|cpp|h|html|css|sql|yaml|yml|toml|ini|log|sh|xml|rs)$/i

export function isTextFile(f: File): boolean {
  return f.type.startsWith('text/') || f.type === 'application/json' || TEXT_EXT.test(f.name)
}

export async function readTextFile(f: File): Promise<string> {
  if (f.size > MAX_TEXT_FILE) throw new Error(`الملف ${f.name} أكبر من 100 كيلوبايت`)
  return f.text()
}

const PDFJS = 'https://cdn.jsdelivr.net/npm/pdfjs-dist@4.10.38/build/'

/** Reads the text of a PDF in the browser with Mozilla's pdf.js (loaded once, pinned version). */
export async function readPdfText(f: File): Promise<string> {
  if (f.size > 15 * 1024 * 1024) throw new Error(`الملف ${f.name} أكبر من 15 ميجا`)
  const pdfjs: any = await import(/* @vite-ignore */ PDFJS + 'pdf.min.mjs')
  pdfjs.GlobalWorkerOptions.workerSrc = PDFJS + 'pdf.worker.min.mjs'
  const doc = await pdfjs.getDocument({ data: new Uint8Array(await f.arrayBuffer()) }).promise
  let out = ''
  const pages = Math.min(doc.numPages, 40)
  for (let i = 1; i <= pages && out.length < MAX_TEXT_FILE; i++) {
    const tc = await (await doc.getPage(i)).getTextContent()
    out += `\n--- صفحة ${i} ---\n` + tc.items.map((it: any) => it.str).join(' ')
  }
  out = out.trim()
  if (!out) throw new Error(`مفيش نص في ${f.name} (ممكن يكون صور ممسوحة، مش بقرا النص من الصور في PDF)`)
  if (doc.numPages > pages) out += `\n[اتقرا أول ${pages} صفحة من ${doc.numPages}]`
  return out.slice(0, MAX_TEXT_FILE)
}

/** Samples 6 frames of a video into one labelled contact-sheet image for the vision model. */
export function videoContactSheet(f: File): Promise<Attachment> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(f)
    const v = document.createElement('video')
    v.muted = true
    v.playsInline = true
    v.preload = 'auto'
    const fail = (m: string) => {
      URL.revokeObjectURL(url)
      reject(new Error(m))
    }
    v.onerror = () => fail('المتصفح مش قادر يفتح الفيديو ده')
    v.onloadedmetadata = async () => {
      try {
        const d = v.duration
        if (!isFinite(d) || d <= 0) return fail('مش قادر أعرف مدة الفيديو')
        const n = 6, cols = 3, tw = 427, th = Math.round(tw * ((v.videoHeight || 9) / (v.videoWidth || 16)))
        const c = document.createElement('canvas')
        c.width = tw * cols
        c.height = th * Math.ceil(n / cols)
        const g = c.getContext('2d')!
        g.fillStyle = '#000'
        g.fillRect(0, 0, c.width, c.height)
        for (let i = 0; i < n; i++) {
          const t = Math.min(d - 0.05, ((i + 0.5) / n) * d)
          await new Promise<void>((ok, no) => {
            v.onseeked = () => ok()
            v.onerror = () => no(new Error('فشل قراءة لقطة'))
            v.currentTime = Math.max(0, t)
          })
          const x = (i % cols) * tw, y = Math.floor(i / cols) * th
          g.drawImage(v, x, y, tw, th)
          g.fillStyle = 'rgba(0,0,0,.6)'
          g.fillRect(x, y, 70, 22)
          g.fillStyle = '#fff'
          g.font = '16px sans-serif'
          g.fillText(Math.round(t) + 's', x + 6, y + 16)
        }
        URL.revokeObjectURL(url)
        resolve({ kind: 'image', name: f.name + ' (6 لقطات من الفيديو)', dataUrl: c.toDataURL('image/jpeg', 0.75) })
      } catch (e) {
        fail(e instanceof Error ? e.message : 'مشكلة في الفيديو')
      }
    }
    v.src = url
  })
}

export function fileBlock(name: string, text: string): string {
  return `📎 ${name}\n\`\`\`\n${text}\n\`\`\``
}

export function shrinkImage(f: File, maxSide = 1280, quality = 0.72): Promise<Attachment> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(f)
    const img = new Image()
    img.onload = () => {
      const scale = Math.min(1, maxSide / Math.max(img.width, img.height))
      const c = document.createElement('canvas')
      c.width = Math.max(1, Math.round(img.width * scale))
      c.height = Math.max(1, Math.round(img.height * scale))
      c.getContext('2d')!.drawImage(img, 0, 0, c.width, c.height)
      URL.revokeObjectURL(url)
      resolve({ kind: 'image', name: f.name, dataUrl: c.toDataURL('image/jpeg', quality) })
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('مش قادر أفتح الصورة'))
    }
    img.src = url
  })
}

type Rec = { lang: string; interimResults: boolean; continuous: boolean; start(): void; stop(): void; onresult: ((e: any) => void) | null; onend: (() => void) | null; onerror: ((e: any) => void) | null }

export function speechRecognitionCtor(): (new () => Rec) | null {
  const w = window as any
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null
}

export const canSpeak = () => typeof window !== 'undefined' && 'speechSynthesis' in window

export function speak(text: string): void {
  if (!canSpeak()) return
  window.speechSynthesis.cancel()
  const clean = text.replace(/```[\s\S]*?```/g, ' كود ').replace(/[*_#`>]/g, '').slice(0, 1500)
  const u = new SpeechSynthesisUtterance(clean)
  u.lang = /[\u0600-\u06FF]/.test(clean) ? 'ar-EG' : 'en-US'
  window.speechSynthesis.speak(u)
}

export function stopSpeaking(): void {
  if (canSpeak()) window.speechSynthesis.cancel()
}
