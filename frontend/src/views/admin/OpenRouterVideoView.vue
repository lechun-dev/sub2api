<template>
  <AppLayout>
    <div class="space-y-6">
      <section class="rounded-xl border border-gray-200 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-800">
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-sm font-medium text-gray-900 dark:text-white">
            {{ t('admin.openRouterVideo.mode') }}
          </span>
          <button
            v-for="option in videoModeOptions"
            :key="option.value"
            type="button"
            class="btn"
            :class="videoMode === option.value ? 'btn-primary' : 'btn-secondary'"
            @click="selectVideoMode(option.value)"
          >
            {{ t(option.labelKey) }}
          </button>
        </div>
        <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
          {{ t(videoModeHintKey) }}
        </p>
      </section>

    <div v-if="errorMessage" class="rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700 dark:border-red-800 dark:bg-red-900/20 dark:text-red-300">
      {{ errorMessage }}
    </div>

    <section class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div class="min-w-0">
          <p class="text-sm font-medium text-gray-900 dark:text-white">
            {{ t('admin.openRouterVideo.currentUser', { user: currentUserLabel }) }}
          </p>
          <p v-if="videoMode !== 'openrouter'" class="mt-2 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.openRouterVideo.modeMuseKeyNotUsed') }}
          </p>
          <p v-if="loadingCredential" class="mt-2 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.openRouterVideo.loadingCredential') }}
          </p>
          <template v-else-if="selectedOwnedKey">
            <p class="mt-2 text-sm text-gray-700 dark:text-gray-300">
              {{ t('admin.openRouterVideo.usingOwnedKey', { name: selectedOwnedKey.name, id: selectedOwnedKey.id }) }}
            </p>
            <select
              v-if="ownedGroup4Keys.length > 1"
              v-model.number="selectedAPIKeyId"
              class="input mt-2 max-w-md"
              @change="useSelectedOwnedKey"
            >
              <option v-for="key in ownedGroup4Keys" :key="key.id" :value="key.id">
                {{ key.name }}（#{{ key.id }}）
              </option>
            </select>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.openRouterVideo.ownedKeyHint') }}
            </p>
          </template>
          <template v-else>
            <p class="mt-2 text-sm text-amber-600 dark:text-amber-400">
              {{ t('admin.openRouterVideo.noOwnedKey', { user: currentUserLabel }) }}
            </p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ authStore.isAdmin ? t('admin.openRouterVideo.noOwnedKeyHint') : t('admin.openRouterVideo.noOwnedKeyAdminContact') }}
            </p>
          </template>
          <p v-if="models.length" class="mt-2 text-xs text-emerald-600 dark:text-emerald-400">
            {{ t('admin.openRouterVideo.modelsLoaded', { count: models.length }) }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap gap-2">
          <button
            v-if="!loadingCredential && selectedOwnedKey"
            type="button"
            class="btn btn-secondary whitespace-nowrap"
            :disabled="loadingModels"
            @click="initializeFromCurrentUser"
          >
            {{ loadingModels ? t('admin.openRouterVideo.loading') : t('admin.openRouterVideo.refreshModels') }}
          </button>
          <button
            v-if="!loadingCredential && !selectedOwnedKey && authStore.isAdmin"
            type="button"
            class="btn btn-primary whitespace-nowrap"
            :disabled="creatingCredential"
            @click="createAndUseOwnedKey"
          >
            {{ creatingCredential ? t('admin.openRouterVideo.creatingOwnedKey') : t('admin.openRouterVideo.createOwnedKey') }}
          </button>
        </div>
      </div>
    </section>

    <section class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800">
      <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div class="lg:col-span-2">
          <label class="input-label" for="openrouter-video-model">
            {{ t('admin.openRouterVideo.model') }}
          </label>
          <select
            id="openrouter-video-model"
            v-model="selectedModelId"
            class="input mt-2"
          >
            <option value="" disabled>{{ t('admin.openRouterVideo.modelPlaceholder') }}</option>
            <option v-for="model in models" :key="model.id" :value="model.id">
              {{ model.name || model.id }} — {{ model.id }}
            </option>
          </select>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t(videoMode === 'openrouter' ? 'admin.openRouterVideo.modelHint' : 'admin.openRouterVideo.directModelHint') }}
          </p>
          <p v-if="selectedModel?.description" class="mt-2 max-w-3xl text-xs leading-5 text-gray-500 dark:text-gray-400">
            {{ selectedModel.description }}
          </p>
        </div>

        <div class="lg:col-span-2">
          <label class="input-label" for="openrouter-video-prompt">
            {{ t('admin.openRouterVideo.prompt') }}
          </label>
          <textarea
            id="openrouter-video-prompt"
            v-model="prompt"
            class="input mt-2 min-h-24 resize-y"
            rows="4"
            :placeholder="t('admin.openRouterVideo.promptPlaceholder')"
          />
        </div>

        <div>
          <label class="input-label" for="openrouter-video-resolution">
            {{ t('admin.openRouterVideo.resolution') }}
          </label>
          <select
            v-if="resolutionOptions.length"
            id="openrouter-video-resolution"
            v-model="resolution"
            class="input mt-2"
          >
            <option v-for="option in resolutionOptions" :key="option" :value="option">
              {{ option }}
            </option>
          </select>
          <input
            v-else
            id="openrouter-video-resolution"
            v-model.trim="resolution"
            class="input mt-2"
            type="text"
          />
        </div>

        <div>
          <label class="input-label" for="openrouter-video-duration">
            {{ t('admin.openRouterVideo.duration') }}
          </label>
          <select
            v-if="durationOptions.length"
            id="openrouter-video-duration"
            v-model.number="duration"
            class="input mt-2"
          >
            <option v-for="option in durationOptions" :key="option" :value="option">
              {{ option }}
            </option>
          </select>
          <input
            v-else
            id="openrouter-video-duration"
            v-model.number="duration"
            class="input mt-2"
            type="number"
            min="1"
          />
        </div>

        <div>
          <label class="input-label" for="openrouter-video-aspect-ratio">
            {{ t('admin.openRouterVideo.aspectRatio') }}
          </label>
          <select
            v-if="aspectRatioOptions.length"
            id="openrouter-video-aspect-ratio"
            v-model="aspectRatio"
            class="input mt-2"
          >
            <option value="">{{ t('admin.openRouterVideo.defaultAspectRatio') }}</option>
            <option v-for="option in aspectRatioOptions" :key="option" :value="option">
              {{ option }}
            </option>
          </select>
          <input
            v-else
            id="openrouter-video-aspect-ratio"
            v-model.trim="aspectRatio"
            class="input mt-2"
            type="text"
          />
        </div>

        <div class="lg:col-span-2">
          <label class="input-label" for="openrouter-video-advanced">
            {{ t('admin.openRouterVideo.advanced') }}
          </label>
          <textarea
            id="openrouter-video-advanced"
            v-model="advancedJSON"
            class="input mt-2 min-h-20 font-mono text-xs"
            rows="2"
            :placeholder="advancedPlaceholderExample"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.openRouterVideo.advancedHint') }}
          </p>
        </div>
      </div>

      <div v-if="pricingEntries.length" class="mt-4">
        <p class="text-xs font-medium text-gray-600 dark:text-gray-300">
          {{ t('admin.openRouterVideo.pricing') }}
        </p>
        <div class="mt-1 flex flex-wrap gap-1.5">
          <code
            v-for="[sku, price] in pricingEntries"
            :key="sku"
            class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-gray-300"
          >
            {{ sku }}: {{ price }}
          </code>
        </div>
      </div>

      <p class="mt-4 text-xs text-amber-600 dark:text-amber-400">
        {{ t(videoMode === 'openrouter' ? 'admin.openRouterVideo.costWarning' : 'admin.openRouterVideo.directCostHint') }}
      </p>

      <div class="mt-4 flex flex-wrap items-center gap-3">
        <button
          type="button"
          class="btn btn-primary"
          :disabled="submitting"
          @click="submitVideo"
        >
          {{ submitting ? t('admin.openRouterVideo.submitting') : t('admin.openRouterVideo.submit') }}
        </button>
        <button
          v-if="jobId"
          type="button"
          class="btn btn-secondary"
          :disabled="isPolling"
          @click="refreshStatus"
        >
          {{ t('admin.openRouterVideo.refresh') }}
        </button>
      </div>
    </section>

    <section
      v-if="job"
      class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800"
    >
      <div class="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
        <div>
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.openRouterVideo.jobId') }}：</span>
          <code class="break-all text-gray-900 dark:text-white">{{ jobId }}</code>
        </div>
        <div>
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.openRouterVideo.status') }}：</span>
          <span class="font-medium text-gray-900 dark:text-white">{{ statusText }}</span>
        </div>
        <div v-if="usageCost !== null">
          <span class="text-gray-500 dark:text-gray-400">{{ t('admin.openRouterVideo.cost') }}：</span>
          <span class="font-semibold text-gray-900 dark:text-white">{{ formatUsd(usageCost) }}</span>
        </div>
        <div v-else class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.openRouterVideo.costPending') }}
        </div>
        <div v-if="isPolling" class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.openRouterVideo.elapsed', { seconds: elapsedSeconds }) }}
        </div>
      </div>

      <div v-if="job.error" class="mt-3 break-words text-xs text-red-600 dark:text-red-400">
        {{ errorTextFromJob }}
      </div>

      <div v-if="videoURL" class="mt-4 space-y-3">
        <video :src="videoURL" class="max-h-[600px] w-full rounded-lg bg-black" controls />
        <div class="flex flex-wrap items-center gap-3">
          <button type="button" class="btn btn-primary" @click="downloadVideo">
            {{ t('admin.openRouterVideo.download') }}
          </button>
          <span v-if="videoBytes !== null" class="text-xs text-gray-500 dark:text-gray-400">
            {{ videoBytes }} bytes
          </span>
        </div>
      </div>
      <div v-else-if="videoLoading" class="mt-4 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.openRouterVideo.loadingVideo') }}
      </div>

      <details class="mt-4 text-xs text-gray-500 dark:text-gray-400">
        <summary class="cursor-pointer">{{ t('admin.openRouterVideo.rawResponse') }}</summary>
        <pre class="mt-2 overflow-x-auto rounded-lg bg-gray-50 p-3 dark:bg-dark-900">{{ JSON.stringify(job, null, 2) }}</pre>
      </details>
    </section>

    <section class="rounded-xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-800">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div class="min-w-0">
          <h2 class="text-base font-semibold text-gray-900 dark:text-white">
            {{ t('admin.openRouterVideo.historyTitle') }}
          </h2>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.openRouterVideo.historyHint') }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-3">
          <label v-if="authStore.isAdmin" class="flex items-center gap-1 text-xs text-gray-600 dark:text-gray-300">
            <input v-model="historyIncludeAll" type="checkbox" :disabled="historyLoading" @change="loadHistory" />
            {{ t('admin.openRouterVideo.historyViewAll') }}
          </label>
          <button type="button" class="btn btn-secondary" :disabled="historyLoading" @click="loadHistory">
            {{ t('admin.openRouterVideo.historyRefresh') }}
          </button>
        </div>
      </div>

      <p v-if="historyError" class="mt-3 break-words text-xs text-red-600 dark:text-red-400">
        {{ historyError }}
      </p>
      <div v-if="historyLoading" class="mt-4 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.openRouterVideo.historyLoading') }}
      </div>
      <p v-else-if="!historyItems.length" class="mt-4 text-sm text-gray-500 dark:text-gray-400">
        {{ t('admin.openRouterVideo.historyEmpty') }}
      </p>
      <ul v-else class="mt-4 divide-y divide-gray-200 dark:divide-dark-700">
        <li v-for="item in historyItems" :key="item.id" class="py-4 first:pt-0 last:pb-0">
          <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2 text-sm">
                <span class="font-medium text-gray-900 dark:text-white">{{ item.model }}</span>
                <span class="rounded bg-blue-50 px-2 py-0.5 text-xs text-blue-700 dark:bg-blue-900/30 dark:text-blue-300">
                  {{ historyProviderLabel(item.provider) }}
                </span>
                <span class="rounded bg-gray-100 px-2 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{ historyStatusText(item.status) }}
                </span>
                <span v-if="item.usage_cost !== null" class="font-semibold text-gray-900 dark:text-white">
                  {{ formatUsd(item.usage_cost) }}
                </span>
              </div>
              <p class="mt-1 break-words text-sm text-gray-700 dark:text-gray-300">
                {{ item.prompt || t('admin.openRouterVideo.historyPromptEmpty') }}
              </p>
              <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
                <span v-if="historyMeta(item)">{{ historyMeta(item) }}</span>
                <span>{{ t('admin.openRouterVideo.historyCreatedAt') }}: {{ formatHistoryDate(item.created_at) }}</span>
                <span v-if="historyIncludeAll && authStore.isAdmin">
                  {{ t('admin.openRouterVideo.historyOwner') }}: {{ item.owner_label || `#${item.user_id}` }}
                </span>
              </div>
              <p v-if="item.file_expired" class="mt-1 text-xs text-amber-600 dark:text-amber-400">
                {{ t('admin.openRouterVideo.historyFileExpired') }}
              </p>
              <p v-else-if="item.error_message" class="mt-1 break-words text-xs text-red-600 dark:text-red-400">
                {{ item.error_message }}
              </p>
            </div>
            <div class="flex shrink-0 flex-wrap gap-2">
              <button type="button" class="btn btn-secondary" :disabled="videoLoading" @click="openHistoryItem(item)">
                {{ t('admin.openRouterVideo.historyView') }}
              </button>
              <button
                type="button"
                class="btn btn-secondary"
                :disabled="historyDeletingId === item.id"
                @click="deleteHistoryItem(item)"
              >
                {{ historyDeletingId === item.id ? t('admin.openRouterVideo.historyDeleting') : t('admin.openRouterVideo.historyDelete') }}
              </button>
            </div>
          </div>
        </li>
      </ul>
    </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { keysAPI } from '@/api'
import { apiClient } from '@/api/client'
import { buildGatewayUrl } from '@/api/url'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAuthStore } from '@/stores'
import type { ApiKey } from '@/types'
import {
  buildVideoRequestBody,
  defaultVideoAspectRatio,
  defaultVideoDuration,
  defaultVideoResolution,
  extractGatewayErrorMessage,
  formatUsd,
  isUsableOwnedGroup4VideoKey,
  parseAdvancedVideoParams,
  terminalVideoJobStatuses,
  videoDurationOptions,
  videoJobStatusKey,
} from './openRouterVideoHelpers'
import type {
  OpenRouterVideoHistoryItem,
  OpenRouterVideoJob,
  OpenRouterVideoModel,
  VideoMode,
} from './openRouterVideoHelpers'

const { t } = useI18n()

const authStore = useAuthStore()
const POLL_INTERVAL_MS = 5000
const advancedPlaceholderExample = '{"generate_audio": false}'

const apiKey = ref('')
const videoMode = ref<VideoMode>('openrouter')
const videoModeOptions: Array<{ value: VideoMode; labelKey: string }> = [
  { value: 'openrouter', labelKey: 'admin.openRouterVideo.modeOpenRouter' },
  { value: 'meta_api', labelKey: 'admin.openRouterVideo.modeMetaApi' },
  { value: 'muse_subscription', labelKey: 'admin.openRouterVideo.modeMuseSubscription' },
]
const ownedGroup4Keys = ref<ApiKey[]>([])
const selectedAPIKeyId = ref<number | null>(null)
const loadingCredential = ref(false)
const creatingCredential = ref(false)
const models = ref<OpenRouterVideoModel[]>([])
const selectedModelId = ref('')
const prompt = ref('')
const resolution = ref('')
const duration = ref<number | null>(null)
const aspectRatio = ref('')
const advancedJSON = ref('')

const loadingModels = ref(false)
const submitting = ref(false)
const jobId = ref('')
const job = ref<OpenRouterVideoJob | null>(null)
const errorMessage = ref('')
const videoURL = ref('')
const videoBytes = ref<number | null>(null)
const videoLoading = ref(false)
const historyItems = ref<OpenRouterVideoHistoryItem[]>([])
const historyLoading = ref(false)
const historyError = ref('')
const historyIncludeAll = ref(false)
const historyDeletingId = ref<number | null>(null)

const isPolling = ref(false)
const elapsedSeconds = ref(0)
let pollGeneration = 0
let elapsedTimer: ReturnType<typeof setInterval> | undefined

interface GatewayRequestInit {
  method?: string
  headers?: Record<string, string>
  body?: string
}

const selectedModel = computed(
  () => models.value.find((model) => model.id === selectedModelId.value) ?? null,
)
const videoModeHintKey = computed(() => {
  if (videoMode.value === 'meta_api') return 'admin.openRouterVideo.modeHintMetaApi'
  if (videoMode.value === 'muse_subscription') return 'admin.openRouterVideo.modeHintMuseSubscription'
  return 'admin.openRouterVideo.modeHintOpenRouter'
})
const currentUserLabel = computed(
  () => authStore.user?.username || authStore.user?.email || (authStore.user ? `#${authStore.user.id}` : ''),
)
const selectedOwnedKey = computed(
  () => ownedGroup4Keys.value.find((key) => key.id === selectedAPIKeyId.value) ?? null,
)
const resolutionOptions = computed(() => selectedModel.value?.supported_resolutions ?? [])
const durationOptions = computed(() => videoDurationOptions(selectedModel.value))
const aspectRatioOptions = computed(() => selectedModel.value?.supported_aspect_ratios ?? [])
const pricingEntries = computed(() => Object.entries(selectedModel.value?.pricing_skus ?? {}))
const usageCost = computed(() => {
  const value = job.value?.usage?.cost
  return typeof value === 'number' && Number.isFinite(value) ? value : null
})
const statusText = computed(() => {
  const status = job.value?.status
  if (!status) return ''
  const key = videoJobStatusKey(status)
  const known = new Set(['pending', 'inProgress', 'completed', 'failed', 'cancelled', 'expired'])
  return known.has(key) ? t(`admin.openRouterVideo.${key}`) : status
})
const errorTextFromJob = computed(() => {
  if (!job.value?.error) return ''
  return typeof job.value.error === 'string'
    ? job.value.error
    : JSON.stringify(job.value.error)
})

function historyStatusText(status?: string): string {
  if (!status) return ''
  const key = videoJobStatusKey(status)
  const known = new Set(['pending', 'inProgress', 'completed', 'failed', 'cancelled', 'expired'])
  return known.has(key) ? t(`admin.openRouterVideo.${key}`) : status
}

function historyMeta(item: OpenRouterVideoHistoryItem): string {
  const parts: string[] = []
  if (item.resolution) parts.push(item.resolution)
  if (item.duration_seconds > 0) parts.push(t('admin.openRouterVideo.historyDuration', { seconds: item.duration_seconds }))
  if (item.aspect_ratio) parts.push(item.aspect_ratio)
  return parts.join(' · ')
}

function formatHistoryDate(value: string): string {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString()
}

function errorText(error: unknown): string {
  if (error instanceof Error && error.message) return error.message
  if (error && typeof error === 'object' && 'message' in error) {
    const message = (error as { message?: unknown }).message
    if (typeof message === 'string' && message) return message
  }
  return String(error)
}

function clearVideo(): void {
  if (videoURL.value) URL.revokeObjectURL(videoURL.value)
  videoURL.value = ''
  videoBytes.value = null
}

function cancelPolling(): void {
  pollGeneration++
  isPolling.value = false
  if (elapsedTimer !== undefined) {
    clearInterval(elapsedTimer)
    elapsedTimer = undefined
  }
}

function updateElapsed(): void {
  if (elapsedTimer !== undefined) elapsedSeconds.value += 1
}

function startPolling(jobID: string): void {
  cancelPolling()
  const generation = pollGeneration
  isPolling.value = true
  elapsedSeconds.value = 0
  elapsedTimer = setInterval(updateElapsed, 1000)
  void pollLoop(jobID, generation)
}

async function pollLoop(jobID: string, generation: number): Promise<void> {
  try {
    while (generation === pollGeneration) {
      await new Promise((resolve) => setTimeout(resolve, POLL_INTERVAL_MS))
      if (generation !== pollGeneration) return
      const result = await requestVideoStatus(jobID)
      if (generation !== pollGeneration) return
      job.value = result
      if (result.status === 'completed') {
        cancelPolling()
        await loadVideo(jobID)
        return
      }
      if (result.status && terminalVideoJobStatuses.has(result.status)) {
        cancelPolling()
        void loadHistory()
        return
      }
    }
  } catch (error) {
    if (generation === pollGeneration) {
      cancelPolling()
      errorMessage.value = errorText(error)
    }
  }
}

async function gatewayRequest(path: string, init?: GatewayRequestInit): Promise<OpenRouterVideoJob> {
  const response = await fetch(buildGatewayUrl(path), {
    ...init,
    headers: {
      Authorization: `Bearer ${apiKey.value.trim()}`,
      Accept: 'application/json',
      ...(init?.headers ?? {}),
    },
  })
  const text = await response.text()
  let payload: unknown = null
  if (text) {
    try {
      payload = JSON.parse(text)
    } catch {
      payload = text
    }
  }
  if (!response.ok) {
    const fallback = t('admin.openRouterVideo.requestFailed', { status: response.status })
    throw new Error(extractGatewayErrorMessage(payload, fallback))
  }
  return (payload ?? {}) as OpenRouterVideoJob
}

function jobPath(jobID: string): string {
  return `/v1/videos/${encodeURIComponent(jobID)}`
}

function historyItemMode(item: OpenRouterVideoHistoryItem): VideoMode {
  if (item.provider === 'meta_api' || item.provider === 'muse_subscription') return item.provider
  return 'openrouter'
}

function historyProviderLabel(provider?: string): string {
  if (provider === 'meta_api') return t('admin.openRouterVideo.providerMetaApi')
  if (provider === 'muse_subscription') return t('admin.openRouterVideo.providerMuseSubscription')
  return t('admin.openRouterVideo.providerOpenRouter')
}

async function selectVideoMode(mode: VideoMode): Promise<void> {
  if (mode === videoMode.value) return
  cancelPolling()
  clearVideo()
  jobId.value = ''
  job.value = null
  errorMessage.value = ''
  models.value = []
  selectedModelId.value = ''
  videoMode.value = mode
  await loadModels()
}

async function requestVideoStatus(jobID: string): Promise<OpenRouterVideoJob> {
  if (videoMode.value === 'openrouter') return gatewayRequest(jobPath(jobID))
  const { data } = await apiClient.get<OpenRouterVideoJob>(
    `/muse-video/videos/${encodeURIComponent(jobID)}`,
    { params: { provider: videoMode.value } },
  )
  return data ?? {}
}

async function requestVideoCreate(body: Record<string, unknown>): Promise<OpenRouterVideoJob> {
  if (videoMode.value === 'openrouter') {
    return gatewayRequest('/v1/videos', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  }
  const { data } = await apiClient.post<OpenRouterVideoJob>('/muse-video/videos', body, {
    params: { provider: videoMode.value },
  })
  return data ?? {}
}

async function requestVideoContentBlob(jobID: string): Promise<Blob> {
  if (videoMode.value === 'openrouter') {
    const response = await fetch(buildGatewayUrl(`${jobPath(jobID)}/content?index=0`), {
      headers: { Authorization: `Bearer ${apiKey.value.trim()}` },
    })
    if (!response.ok) {
      const text = await response.text()
      let payload: unknown = text
      try {
        payload = JSON.parse(text)
      } catch {
        // Keep the plain body as the fallback error message.
      }
      const fallback = t('admin.openRouterVideo.requestFailed', { status: response.status })
      throw new Error(extractGatewayErrorMessage(payload, fallback))
    }
    return response.blob()
  }
  const { data } = await apiClient.get<Blob>(
    `/muse-video/videos/${encodeURIComponent(jobID)}/content`,
    { params: { provider: videoMode.value }, responseType: 'blob' },
  )
  return data
}

async function loadOwnedGroup4Keys(): Promise<void> {
  const user = authStore.user
  if (!user) {
    ownedGroup4Keys.value = []
    return
  }
  const collected: ApiKey[] = []
  for (let page = 1; page <= 50; page += 1) {
    const response = await keysAPI.list(page, 100, {
      group_id: 4,
      status: 'active',
    })
    const items = response.items ?? []
    collected.push(...items.filter((key) => isUsableOwnedGroup4VideoKey(key, user.id)))
    if (page >= (response.pages || 1) || items.length === 0) break
  }
  ownedGroup4Keys.value = collected.sort((a, b) => b.id - a.id)
}

async function initializeFromCurrentUser(): Promise<void> {
  if (loadingCredential.value) return
  if (!authStore.user) {
    errorMessage.value = t('admin.openRouterVideo.currentUserMissing')
    return
  }
  loadingCredential.value = true
  errorMessage.value = ''
  try {
    await loadOwnedGroup4Keys()
    if (!ownedGroup4Keys.value.length) {
      apiKey.value = ''
      selectedAPIKeyId.value = null
      models.value = []
      selectedModelId.value = ''
      return
    }
    const selected =
      ownedGroup4Keys.value.find((key) => key.id === selectedAPIKeyId.value) ??
      ownedGroup4Keys.value[0]
    selectedAPIKeyId.value = selected.id
    apiKey.value = selected.key
    await loadModels()
  } catch (error) {
    errorMessage.value = errorText(error)
  } finally {
    loadingCredential.value = false
  }
}

async function useSelectedOwnedKey(): Promise<void> {
  const key = selectedOwnedKey.value
  if (!key) return
  apiKey.value = key.key
  await loadModels()
}

async function createAndUseOwnedKey(): Promise<void> {
  if (creatingCredential.value) return
  if (!authStore.isAdmin) {
    errorMessage.value = t('admin.openRouterVideo.adminOnlyCreateKey')
    return
  }
  const user = authStore.user
  if (!user) {
    errorMessage.value = t('admin.openRouterVideo.currentUserMissing')
    return
  }
  creatingCredential.value = true
  errorMessage.value = ''
  try {
    const created = await keysAPI.create('OpenRouter 视频页面', 4)
    const createdKey = created.key || ''
    if (created?.id && createdKey) {
      ownedGroup4Keys.value = [
        created,
        ...ownedGroup4Keys.value.filter((key) => key.id !== created.id),
      ]
      selectedAPIKeyId.value = created.id
      apiKey.value = createdKey
      await loadModels()
      return
    }
    await initializeFromCurrentUser()
  } catch (error) {
    errorMessage.value = errorText(error)
  } finally {
    creatingCredential.value = false
  }
}

async function loadModels(): Promise<void> {
  if (videoMode.value === 'openrouter' && !apiKey.value.trim()) {
    errorMessage.value = t('admin.openRouterVideo.apiKeyRequired')
    return
  }
  loadingModels.value = true
  errorMessage.value = ''
  try {
    let list: OpenRouterVideoModel[] = []
    if (videoMode.value === 'openrouter') {
      const result = await gatewayRequest('/v1/videos/models')
      const data = (result as { data?: unknown }).data
      list = Array.isArray(data) ? (data as OpenRouterVideoModel[]) : []
    } else {
      const { data } = await apiClient.get<OpenRouterVideoModel[]>('/muse-video/models', {
        params: { provider: videoMode.value },
      })
      list = Array.isArray(data) ? data : []
    }
    if (!list.length) {
      errorMessage.value = t('admin.openRouterVideo.modelsEmpty')
      return
    }
    models.value = list
    if (!list.some((model) => model.id === selectedModelId.value)) {
      const preferredId =
        videoMode.value === 'openrouter' ? 'meta/muse-video-2' : 'muse-video-2.0'
      selectedModelId.value =
        list.find((model) => model.id === preferredId)?.id ?? list[0].id
    }
  } catch (error) {
    errorMessage.value = errorText(error)
  } finally {
    loadingModels.value = false
  }
}

async function refreshStatus(): Promise<void> {
  if (!jobId.value || isPolling.value) return
  errorMessage.value = ''
  try {
    const result = await requestVideoStatus(jobId.value)
    job.value = result
    if (result.status === 'completed') await loadVideo(jobId.value)
    else if (!result.status || !terminalVideoJobStatuses.has(result.status)) startPolling(jobId.value)
    else void loadHistory()
  } catch (error) {
    errorMessage.value = errorText(error)
  }
}

async function submitVideo(): Promise<void> {
  if (submitting.value) return
  errorMessage.value = ''
  if (videoMode.value === 'openrouter' && !apiKey.value.trim()) {
    errorMessage.value = t('admin.openRouterVideo.apiKeyRequired')
    return
  }
  if (!selectedModelId.value) {
    errorMessage.value = t('admin.openRouterVideo.modelRequired')
    return
  }
  if (!prompt.value.trim()) {
    errorMessage.value = t('admin.openRouterVideo.promptRequired')
    return
  }

  let extra: Record<string, unknown>
  try {
    extra = parseAdvancedVideoParams(advancedJSON.value)
  } catch {
    errorMessage.value = t('admin.openRouterVideo.advancedInvalid')
    return
  }

  const body = buildVideoRequestBody(
    {
      model: selectedModelId.value,
      prompt: prompt.value.trim(),
      resolution: resolution.value.trim() || undefined,
      duration: duration.value === null ? undefined : Number(duration.value),
      aspectRatio: aspectRatio.value.trim() || undefined,
    },
    extra,
  )
  if (videoMode.value !== 'openrouter' && selectedAPIKeyId.value) {
    body.api_key_id = selectedAPIKeyId.value
  }

  cancelPolling()
  clearVideo()
  job.value = null
  jobId.value = ''
  submitting.value = true
  try {
    const result = await requestVideoCreate(body)
    if (!result.id) throw new Error(t('admin.openRouterVideo.requestFailed', { status: 'invalid response' }))
    jobId.value = result.id
    job.value = result
    void loadHistory()
    if (result.status === 'completed') await loadVideo(result.id)
    else if (!result.status || !terminalVideoJobStatuses.has(result.status)) startPolling(result.id)
  } catch (error) {
    errorMessage.value = errorText(error)
  } finally {
    submitting.value = false
  }
}

async function loadVideo(jobID: string): Promise<void> {
  videoLoading.value = true
  errorMessage.value = ''
  try {
    const blob = await requestVideoContentBlob(jobID)
    clearVideo()
    videoURL.value = URL.createObjectURL(blob)
    videoBytes.value = blob.size
    void loadHistory()
  } catch (error) {
    errorMessage.value = errorText(error)
  } finally {
    videoLoading.value = false
  }
}

function historyJobFromItem(item: OpenRouterVideoHistoryItem): OpenRouterVideoJob {
  return {
    id: item.job_id,
    status: item.status,
    model: item.model,
    usage: item.usage_cost === null ? null : { cost: item.usage_cost },
    error: item.error_message || undefined,
  }
}

async function loadHistory(): Promise<void> {
  if (!authStore.user) {
    historyItems.value = []
    return
  }
  historyLoading.value = true
  historyError.value = ''
  try {
    const params: Record<string, string | number> = { page: 1, page_size: 20 }
    if (authStore.isAdmin && historyIncludeAll.value) params.scope = 'all'
    const { data } = await apiClient.get<{ items?: OpenRouterVideoHistoryItem[] }>(
      '/openrouter-video/history',
      { params },
    )
    historyItems.value = Array.isArray(data?.items) ? data.items : []
    if (!jobId.value && !historyIncludeAll.value) {
      const pending = historyItems.value.find(
        (item) => !item.status || !terminalVideoJobStatuses.has(item.status),
      )
      if (pending && (historyItemMode(pending) !== 'openrouter' || apiKey.value.trim())) {
        await openHistoryItem(pending)
      }
    }
  } catch (error) {
    historyError.value = errorText(error) || t('admin.openRouterVideo.historyLoadFailed')
  } finally {
    historyLoading.value = false
  }
}

async function loadHistoryVideo(item: OpenRouterVideoHistoryItem): Promise<void> {
  videoLoading.value = true
  errorMessage.value = ''
  try {
    const response = await apiClient.get<Blob>(
      `/openrouter-video/history/${item.id}/content`,
      { responseType: 'blob' },
    )
    const blob = response.data
    clearVideo()
    videoURL.value = URL.createObjectURL(blob)
    videoBytes.value = blob.size
  } catch (error) {
    errorMessage.value = `${t('admin.openRouterVideo.historyDownloadFailed')}: ${errorText(error)}`
  } finally {
    videoLoading.value = false
  }
}

async function openHistoryItem(item: OpenRouterVideoHistoryItem): Promise<void> {
  cancelPolling()
  clearVideo()
  errorMessage.value = ''
  const mode = historyItemMode(item)
  if (videoMode.value !== mode) {
    videoMode.value = mode
    selectedModelId.value = ''
    await loadModels()
  }
  jobId.value = item.job_id
  job.value = historyJobFromItem(item)
  if (item.has_file) {
    await loadHistoryVideo(item)
    return
  }
  if (!item.status || !terminalVideoJobStatuses.has(item.status)) {
    startPolling(item.job_id)
    return
  }
  if (item.status === 'completed') {
    if (item.file_expired) {
      errorMessage.value = t('admin.openRouterVideo.historyFileExpired')
      return
    }
    await loadVideo(item.job_id)
    void loadHistory()
  }
}

async function deleteHistoryItem(item: OpenRouterVideoHistoryItem): Promise<void> {
  if (!window.confirm(t('admin.openRouterVideo.historyDeleteConfirm'))) return
  historyDeletingId.value = item.id
  historyError.value = ''
  try {
    await apiClient.delete(`/openrouter-video/history/${item.id}`)
    historyItems.value = historyItems.value.filter((row) => row.id !== item.id)
    if (jobId.value === item.job_id) {
      cancelPolling()
      clearVideo()
      jobId.value = ''
      job.value = null
    }
  } catch (error) {
    historyError.value = `${t('admin.openRouterVideo.historyDeleteFailed')}: ${errorText(error)}`
  } finally {
    historyDeletingId.value = null
  }
}

function downloadVideo(): void {
  if (!videoURL.value) return
  const link = document.createElement('a')
  link.href = videoURL.value
  link.download = `openrouter-video-${jobId.value}.mp4`
  link.click()
}

watch(selectedModel, (model) => {
  resolution.value = defaultVideoResolution(model)
  duration.value = defaultVideoDuration(model) ?? null
  aspectRatio.value = defaultVideoAspectRatio(model)
})

onMounted(async () => {
  await initializeFromCurrentUser()
  await loadHistory()
})

onBeforeUnmount(() => {
  cancelPolling()
  clearVideo()
})
</script>
