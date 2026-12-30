import { describe, expect, it } from 'vitest'

import {
  buildVideoRequestBody,
  defaultVideoAspectRatio,
  defaultVideoDuration,
  defaultVideoResolution,
  extractGatewayErrorMessage,
  formatUsd,
  parseAdvancedVideoParams,
  videoDurationOptions,
  videoJobStatusKey,
} from '../openRouterVideoHelpers'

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
})
