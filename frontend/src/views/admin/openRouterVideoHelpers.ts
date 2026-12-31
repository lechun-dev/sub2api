export interface OpenRouterVideoModel {
  id: string
  name?: string
  description?: string
  supported_resolutions?: string[] | null
  supported_durations?: number[] | null
  supported_aspect_ratios?: string[] | null
  pricing_skus?: Record<string, string> | null
}

export interface OpenRouterVideoUsage {
  cost?: number | null
  [key: string]: unknown
}

export interface OpenRouterVideoJob {
  id?: string
  status?: string
  usage?: OpenRouterVideoUsage | null
  error?: unknown
  [key: string]: unknown
}

export type VideoMode = 'openrouter' | 'meta_api' | 'muse_subscription'

export interface OpenRouterVideoHistoryItem {
  id: number
  job_id: string
  user_id: number
  provider?: VideoMode | string
  owner_label?: string
  model: string
  prompt: string
  resolution: string
  duration_seconds: number
  aspect_ratio: string
  status: string
  usage_cost: number | null
  error_message?: string
  has_file: boolean
  file_expired?: boolean
  file_size: number
  created_at: string
  updated_at: string
  completed_at?: string | null
  expires_at: string
}

export const terminalVideoJobStatuses = new Set([
  'completed',
  'failed',
  'cancelled',
  'expired',
])

function positiveDurations(model?: OpenRouterVideoModel | null): number[] {
  const values = new Set<number>()
  for (const raw of model?.supported_durations ?? []) {
    const value = Number(raw)
    if (Number.isFinite(value) && value > 0) values.add(value)
  }
  return [...values].sort((a, b) => a - b)
}

export function videoDurationOptions(model?: OpenRouterVideoModel | null): number[] {
  return positiveDurations(model)
}

export function defaultVideoResolution(model?: OpenRouterVideoModel | null): string {
  return model?.supported_resolutions?.[0] ?? ''
}

export function defaultVideoDuration(model?: OpenRouterVideoModel | null): number | undefined {
  return positiveDurations(model)[0]
}

export function defaultVideoAspectRatio(model?: OpenRouterVideoModel | null): string {
  const options = model?.supported_aspect_ratios ?? []
  if (options.includes('16:9')) return '16:9'
  return options[0] ?? ''
}

export function parseAdvancedVideoParams(raw: string): Record<string, unknown> {
  const value = raw.trim()
  if (!value) return {}
  let parsed: unknown
  try {
    parsed = JSON.parse(value)
  } catch {
    throw new Error('advancedInvalid')
  }
  if (parsed === null || Array.isArray(parsed) || typeof parsed !== 'object') {
    throw new Error('advancedInvalid')
  }
  return parsed as Record<string, unknown>
}

export interface VideoRequestFields {
  model: string
  prompt: string
  resolution?: string
  duration?: number
  aspectRatio?: string
}

export function buildVideoRequestBody(
  fields: VideoRequestFields,
  extra?: Record<string, unknown>,
): Record<string, unknown> {
  const body: Record<string, unknown> = { ...(extra ?? {}) }
  body.model = fields.model
  body.prompt = fields.prompt
  if (fields.resolution) body.resolution = fields.resolution
  if (typeof fields.duration === 'number' && fields.duration > 0) body.duration = fields.duration
  if (fields.aspectRatio) body.aspect_ratio = fields.aspectRatio
  return body
}

function errorMessageFrom(value: unknown): string {
  if (typeof value === 'string') return value.trim()
  if (value && typeof value === 'object') {
    const record = value as Record<string, unknown>
    return errorMessageFrom(record.message) || errorMessageFrom(record.error)
  }
  return ''
}

export function extractGatewayErrorMessage(payload: unknown, fallback: string): string {
  if (payload && typeof payload === 'object') {
    const record = payload as Record<string, unknown>
    return (
      errorMessageFrom(record.error) ||
      errorMessageFrom(record.message) ||
      errorMessageFrom(record.detail) ||
      fallback
    )
  }
  return errorMessageFrom(payload) || fallback
}

export function videoJobStatusKey(status?: string): string {
  switch (status) {
    case 'pending':
      return 'pending'
    case 'in_progress':
      return 'inProgress'
    case 'completed':
      return 'completed'
    case 'failed':
      return 'failed'
    case 'cancelled':
      return 'cancelled'
    case 'expired':
      return 'expired'
    default:
      return status || 'pending'
  }
}

export function formatUsd(value: number): string {
  if (!Number.isFinite(value)) return '-'
  if (value === 0) return '$0'
  return `$${value.toFixed(8).replace(/0+$/, '').replace(/\.$/, '')}`
}

export interface OwnedVideoAPIKeyLike {
  user_id: number
  group_id: number | null
  status: string
  key: string
}

export function isUsableOwnedGroup4VideoKey(
  key: OwnedVideoAPIKeyLike | null | undefined,
  userID: number,
): boolean {
  return (
    !!key &&
    key.user_id === userID &&
    key.group_id === 4 &&
    key.status === 'active' &&
    typeof key.key === 'string' &&
    key.key.trim().length > 0
  )
}
