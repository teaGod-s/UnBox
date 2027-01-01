import { describe, expect, it } from 'vitest'
import { isMpvUnavailableError, mpvInstallHint, playbackPlanForMode, resolvePlaybackFallback, shouldPauseStalePlayback, shouldRecordVodProgress, shouldShowMpvInstallPrompt } from './playbackScope'

describe('playback scope', () => {
  it('only exposes the plan belonging to the active page', () => {
    const plans = { live: { ID: 'live-1' }, vod: { ID: 'vod-1' } }
    expect(playbackPlanForMode('live', plans)).toEqual(plans.live)
    expect(playbackPlanForMode('vod', plans)).toEqual(plans.vod)
    expect(playbackPlanForMode('home', plans)).toBeNull()
    expect(playbackPlanForMode('live', plans, 'vod')).toBeNull()
  })

  it('allows the library page to reuse the vod playback slot', () => {
    const plans = { live: 'live-plan', vod: 'library-plan' }
    expect(playbackPlanForMode('library', plans, 'vod')).toBe('library-plan')
  })

  it('keeps the captured fallback scope when the request resolves after a page switch', async () => {
    let resolve!: (plan: { ID: string }) => void
    const request = new Promise<{ ID: string }>(done => { resolve = done })
    const applied: Array<{ scope: string; ID: string }> = []
    let current = true
    const pending = resolvePlaybackFallback('vod', () => request, () => current, (scope, plan) => applied.push({ scope, ID: plan.ID }))

    current = false
    resolve({ ID: 'vod-fallback' })
    await expect(pending).resolves.toBe(false)

    expect(applied).toEqual([])
  })

  it('only pauses a stale request when no newer session owns the player', () => {
    expect(shouldPauseStalePlayback(null)).toBe(true)
    expect(shouldPauseStalePlayback({ scope: 'live', token: 2 })).toBe(false)
  })

  it('rejects late vod progress outside the vod detail page', () => {
    expect(shouldRecordVodProgress('vod', 'detail')).toBe(true)
    expect(shouldRecordVodProgress('library', 'list')).toBe(true)
    expect(shouldRecordVodProgress('live', 'detail')).toBe(false)
    expect(shouldRecordVodProgress('vod', 'list')).toBe(false)
  })

  it('defers mpv prompts on web-capable platforms until playback needs it', () => {
    expect(shouldShowMpvInstallPrompt('windows', false, false)).toBe(false)
    expect(shouldShowMpvInstallPrompt('darwin', false, false)).toBe(false)
    expect(shouldShowMpvInstallPrompt('windows', false, true)).toBe(true)
    expect(shouldShowMpvInstallPrompt('darwin', false, true)).toBe(true)
    expect(shouldShowMpvInstallPrompt('linux', false, false)).toBe(true)
    expect(shouldShowMpvInstallPrompt('windows', true, true)).toBe(false)
  })
})

describe('mpv 缺失', () => {
  // 本地媒体库 / HEVC 的 HLS / RTMP 直接路由到 mpv，不经过 Web 降级，
  // 因此不能只靠 fallback 置位来判断「这次失败是不是缺 mpv」。
  it('识别「缺 mpv」造成的播放失败', () => {
    expect(isMpvUnavailableError('mpv 插件未安装')).toBe(true)
    expect(isMpvUnavailableError('RuntimeError: mpv 插件未安装')).toBe(true)
    expect(isMpvUnavailableError('网络超时')).toBe(false)
    expect(isMpvUnavailableError('')).toBe(false)
  })

  // 便携版 exe 是单文件、不含 mpv，用户往往不知道自己缺了什么。
  it('Windows 的提示点明便携版不含 mpv', () => {
    expect(mpvInstallHint('windows')).toContain('便携版')
  })

  it('其他平台不冒充便携版说法', () => {
    expect(mpvInstallHint('linux')).not.toContain('便携版')
    expect(mpvInstallHint('darwin')).not.toContain('便携版')
  })

  it('macOS 提示说明可用 Homebrew 安装', () => {
    expect(mpvInstallHint('darwin')).toContain('Homebrew')
  })

  it('提示说明哪些内容需要 mpv', () => {
    for (const platform of ['windows', 'linux', 'darwin']) {
      expect(mpvInstallHint(platform)).toContain('HEVC')
    }
  })
})
