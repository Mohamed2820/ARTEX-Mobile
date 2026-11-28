// Pure helpers shared by the screens. Kept free of React and Supabase so they
// can be unit-tested directly.

export type TaskStatus = 'queued' | 'claimed' | 'running' | 'succeeded' | 'failed' | 'canceled'

export const STATUS_LABELS: Record<TaskStatus, string> = {
  queued: 'في الانتظار',
  claimed: 'اتاخدت',
  running: 'بتشتغل',
  succeeded: 'خلصت',
  failed: 'فشلت',
  canceled: 'اتلغت',
}

export function statusLabel(status: string): string {
  return STATUS_LABELS[status as TaskStatus] ?? status
}

export function isActive(status: string): boolean {
  return status === 'queued' || status === 'claimed' || status === 'running'
}

export function formatTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleTimeString('ar-EG', { hour: '2-digit', minute: '2-digit' })
}

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('ar-EG', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })
}

export function formatDuration(seconds: number | null | undefined): string {
  if (seconds == null || Number.isNaN(seconds)) return '—'
  if (seconds < 60) return `${Math.round(seconds)} ث`
  const m = Math.floor(seconds / 60)
  const s = Math.round(seconds % 60)
  return s === 0 ? `${m} د` : `${m} د ${s} ث`
}

/** Turns the composer's textarea into the task payload ريمو executes. */
export function buildPayload(stepsText: string): { steps: { run: string }[] } {
  const steps = stepsText
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0 && !line.startsWith('#'))
    .map((run) => ({ run }))
  return { steps }
}

/** Progress of a task, based on the newest checkpoint it wrote. */
export function stepProgress(totalSteps: number, lastCheckpointStep: number): { done: number; total: number; percent: number } {
  const total = Math.max(totalSteps, 0)
  const done = Math.min(Math.max(lastCheckpointStep, 0), total)
  const percent = total === 0 ? 0 : Math.round((done / total) * 100)
  return { done, total, percent }
}

export interface EventRow {
  id?: number
  seq: number
  kind: 'status' | 'log' | 'stdout' | 'stderr' | 'checkpoint' | 'artifact'
  content: string
  created_at?: string
}

/** Keeps the feed ordered and free of duplicates when realtime and polling overlap. */
export function mergeEvents(existing: EventRow[], incoming: EventRow[]): EventRow[] {
  const bySeq = new Map<number, EventRow>()
  for (const e of existing) bySeq.set(e.seq, e)
  for (const e of incoming) bySeq.set(e.seq, e)
  return [...bySeq.values()].sort((a, b) => a.seq - b.seq)
}

export function eventTone(kind: string): 'status' | 'out' | 'err' | 'checkpoint' | 'log' {
  if (kind === 'status') return 'status'
  if (kind === 'stdout') return 'out'
  if (kind === 'stderr') return 'err'
  if (kind === 'checkpoint') return 'checkpoint'
  return 'log'
}
