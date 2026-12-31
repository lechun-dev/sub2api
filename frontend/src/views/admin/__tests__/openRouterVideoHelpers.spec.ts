import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'

import {
  buildVideoRequestBody,
  defaultVideoAspectRatio,
  defaultVideoDuration,
  defaultVideoResolution,
  extractGatewayErrorMessage,
  formatUsd,
  isUsableOwnedGroup4VideoKey,
  parseAdvancedVideoParams,
  videoDurationOptions,
  videoJobStatusKey,
} from '../openRouterVideoHelpers'
import zh from '@/i18n/locales/zh/admin/openRouterVideo'
import en from '@/i18n/locales/en/admin/openRouterVideo'

const model = {
  id: 'meta/muse-video-2',
  supported_resolutions: ['720p'],
  supported_durations: [-1, 7, 4],
  supported_aspect_ratios: ['1:1', '16:9'],
}

describe('openRouterVideoHelpers', () => {
  it('filters negative durations and provides model defaults', () => {
    expect(videoDurationOptions(model)).toEqual([4, 7])
    expect(defaultVideoDuration(model)).toBe(4)
    expect(defaultVideoResolution(model)).toBe('720p')
    expect(defaultVideoAspectRatio(model)).toBe('16:9')
  })

  it('merges advanced parameters but keeps form fields authoritative', () => {
    expect(
      buildVideoRequestBody(
        {
          model: 'meta/muse-video-2',
          prompt: 'ocean',
          resolution: '720p',
          duration: 4,
          aspectRatio: '16:9',
        },
        { generate_audio: false, model: 'other/model', prompt: 'override' },
      ),
    ).toEqual({
      generate_audio: false,
      model: 'meta/muse-video-2',
      prompt: 'ocean',
      resolution: '720p',
      duration: 4,
      aspect_ratio: '16:9',
    })
  })

  it('rejects non-object advanced JSON', () => {
    expect(parseAdvancedVideoParams('')).toEqual({})
    expect(parseAdvancedVideoParams('{"seed": 7}')).toEqual({ seed: 7 })
    expect(() => parseAdvancedVideoParams('[]')).toThrow('advancedInvalid')
    expect(() => parseAdvancedVideoParams('not json')).toThrow('advancedInvalid')
  })

  it('extracts common gateway error shapes', () => {
    expect(extractGatewayErrorMessage({ error: { message: 'bad model' } }, 'fallback')).toBe('bad model')
    expect(extractGatewayErrorMessage({ message: 'quota exceeded' }, 'fallback')).toBe('quota exceeded')
    expect(extractGatewayErrorMessage({ error: 'blocked' }, 'fallback')).toBe('blocked')
    expect(extractGatewayErrorMessage('plain', 'fallback')).toBe('plain')
    expect(extractGatewayErrorMessage(null, 'fallback')).toBe('fallback')
  })

  it('maps statuses and formats USD costs', () => {
    expect(videoJobStatusKey('in_progress')).toBe('inProgress')
    expect(videoJobStatusKey('mystery')).toBe('mystery')
    expect(formatUsd(0.02)).toBe('$0.02')
    expect(formatUsd(0)).toBe('$0')
    expect(formatUsd(0.00001966)).toBe('$0.00001966')
  })

  it('only accepts an active group-4 API key owned by the current user', () => {
    const key = { user_id: 4, group_id: 4, status: 'active', key: 'sk-test' }
    expect(isUsableOwnedGroup4VideoKey(key, 4)).toBe(true)
    expect(isUsableOwnedGroup4VideoKey({ ...key, user_id: 5 }, 4)).toBe(false)
    expect(isUsableOwnedGroup4VideoKey({ ...key, group_id: 2 }, 4)).toBe(false)
    expect(isUsableOwnedGroup4VideoKey({ ...key, group_id: null }, 4)).toBe(false)
    expect(isUsableOwnedGroup4VideoKey({ ...key, status: 'inactive' }, 4)).toBe(false)
    expect(isUsableOwnedGroup4VideoKey({ ...key, key: '   ' }, 4)).toBe(false)
    expect(isUsableOwnedGroup4VideoKey(null, 4)).toBe(false)
  })
})

describe('openRouterVideo locale messages', () => {
  it('compiles every new zh/en message without vue-i18n placeholder errors', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const messages = { zh, en }
    const i18n = createI18n({
      legacy: false,
      locale: 'zh',
      messages,
      missingWarn: false,
      fallbackWarn: false,
    })

    const leafKeys = (value: unknown, prefix = ''): string[] => {
      if (typeof value !== 'object' || value === null) return [prefix]
      return Object.entries(value as Record<string, unknown>).flatMap(([key, child]) =>
        leafKeys(child, prefix ? `${prefix}.${key}` : key),
      )
    }

    for (const locale of ['zh', 'en'] as const) {
      i18n.global.locale.value = locale
      for (const key of leafKeys(messages[locale], 'openRouterVideo')) {
        i18n.global.t(key, { count: 1, seconds: 1, status: 1 })
      }
    }
    expect(warn).not.toHaveBeenCalled()
    warn.mockRestore()
  })
})
