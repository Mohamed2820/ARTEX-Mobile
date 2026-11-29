import { describe, expect, it } from 'vitest'
import {
  buildPayload,
  eventTone,
  formatDuration,
  isActive,
  mergeEvents,
  statusLabel,
  stepProgress,
} from './format'

describe('statusLabel', () => {
  it('maps every known status to Arabic', () => {
    expect(statusLabel('queued')).toBe('في الانتظار')
    expect(statusLabel('running')).toBe('بتشتغل')
    expect(statusLabel('succeeded')).toBe('خلصت')
    expect(statusLabel('failed')).toBe('فشلت')
  })

  it('passes unknown statuses through untouched', () => {
    expect(statusLabel('weird')).toBe('weird')
  })
})

describe('isActive', () => {
  it('is true only for work still in flight', () => {
    expect(isActive('queued')).toBe(true)
    expect(isActive('running')).toBe(true)
    expect(isActive('succeeded')).toBe(false)
    expect(isActive('canceled')).toBe(false)
  })
})

describe('buildPayload', () => {
  it('splits lines, drops blanks and comments', () => {
    const payload = buildPayload('echo one\n\n# تعليق\n  echo two  \n')
    expect(payload.steps).toEqual([{ run: 'echo one' }, { run: 'echo two' }])
  })

  it('returns no steps for an empty composer', () => {
    expect(buildPayload('   \n \n').steps).toEqual([])
  })
})

describe('stepProgress', () => {
  it('computes done/total from the newest checkpoint', () => {
    expect(stepProgress(4, 2)).toEqual({ done: 2, total: 4, percent: 50 })
  })

  it('clamps nonsense values', () => {
    expect(stepProgress(3, 9)).toEqual({ done: 3, total: 3, percent: 100 })
    expect(stepProgress(0, 0)).toEqual({ done: 0, total: 0, percent: 0 })
  })
})

describe('mergeEvents', () => {
  it('dedupes by seq and keeps order', () => {
    const merged = mergeEvents(
      [{ seq: 2, kind: 'stdout', content: 'b' }, { seq: 1, kind: 'status', content: 'a' }],
      [{ seq: 2, kind: 'stdout', content: 'b2' }, { seq: 3, kind: 'checkpoint', content: 'c' }],
    )
    expect(merged.map((e) => e.seq)).toEqual([1, 2, 3])
    expect(merged[1].content).toBe('b2')
  })
})

describe('formatDuration', () => {
  it('reads naturally in Arabic', () => {
    expect(formatDuration(4)).toBe('4 ث')
    expect(formatDuration(90)).toBe('1 د 30 ث')
    expect(formatDuration(120)).toBe('2 د')
    expect(formatDuration(null)).toBe('—')
  })
})

describe('eventTone', () => {
  it('groups event kinds for styling', () => {
    expect(eventTone('stderr')).toBe('err')
    expect(eventTone('checkpoint')).toBe('checkpoint')
    expect(eventTone('whatever')).toBe('log')
  })
})

import { splitBlocks } from './format'

describe('splitBlocks', () => {
  it('separates text and fenced code', () => {
    const b = splitBlocks('قبل\n```go\nfmt.Println(1)\n```\nبعد')
    expect(b).toEqual([
      { kind: 'text', text: 'قبل' },
      { kind: 'code', text: 'fmt.Println(1)', lang: 'go' },
      { kind: 'text', text: 'بعد' },
    ])
  })
  it('keeps an unfinished fence while streaming', () => {
    const b = splitBlocks('x\n```js\nlet a')
    expect(b[1]).toEqual({ kind: 'code', text: 'let a', lang: 'js' })
  })
  it('treats html as plain text', () => {
    expect(splitBlocks('<img src=x onerror=alert(1)>')).toEqual([{ kind: 'text', text: '<img src=x onerror=alert(1)>' }])
  })
})

import { SECRET_REF_PATTERN } from './format'

describe('connector secret ref', () => {
  it('only allows CONNECTOR_ names, never worker credentials', () => {
    expect(SECRET_REF_PATTERN.test('CONNECTOR_GITHUB_MAIN')).toBe(true)
    expect(SECRET_REF_PATTERN.test('SUPABASE_SERVICE_ROLE_KEY')).toBe(false)
    expect(SECRET_REF_PATTERN.test('connector_x')).toBe(false)
    expect(SECRET_REF_PATTERN.test('CONNECTOR_')).toBe(false)
  })
})

describe('buildPayload connector syntax', () => {
  it('parses @connector prefix and leaves other lines alone', () => {
    expect(buildPayload('echo hi\n@github-main gh api user\n# note')).toEqual({
      steps: [{ run: 'echo hi' }, { run: 'gh api user', connector: 'github-main' }],
    })
  })
})
