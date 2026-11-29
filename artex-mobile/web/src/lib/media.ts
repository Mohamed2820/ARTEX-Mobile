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
