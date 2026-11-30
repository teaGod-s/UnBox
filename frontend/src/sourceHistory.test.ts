import { describe, expect, it } from 'vitest'
import { nextSourceHistory, SOURCE_HISTORY_CLOSED, type SourceHistoryState } from './sourceHistory'

describe('sourceHistory', () => {
  it('opens the panel when everything is closed', () => {
    expect(nextSourceHistory(SOURCE_HISTORY_CLOSED, 'vod')).toBe('vod')
  })

  it('closes the panel when clicking its own toggle again', () => {
    // 回归：旧实现先 close 再 !value，导致点「收起历史」又变回展开。
    const open: SourceHistoryState = 'vod'
    expect(nextSourceHistory(open, 'vod')).toBe(SOURCE_HISTORY_CLOSED)
  })

  it('switches to another panel, closing the previous one', () => {
    expect(nextSourceHistory('vod', 'live')).toBe('live')
    expect(nextSourceHistory('live', 'tls')).toBe('tls')
  })

  it('reopens after switching back and forth', () => {
    let state: SourceHistoryState = SOURCE_HISTORY_CLOSED
    state = nextSourceHistory(state, 'tls')
    state = nextSourceHistory(state, 'tls')
    expect(state).toBe(SOURCE_HISTORY_CLOSED)
    state = nextSourceHistory(state, 'tls')
    expect(state).toBe('tls')
  })
})
