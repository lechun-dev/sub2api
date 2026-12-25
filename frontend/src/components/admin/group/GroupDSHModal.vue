<template>
  <BaseDialog :show="true" :title="title" width="wide" :show-close-button="!saving"
    :close-on-escape="!saving" @close="close">
    <div v-if="!config" class="py-8 text-center text-sm text-gray-500" role="status">
      {{ loadError ? label('failed') : t('common.loading') }}
      <button v-if="loadError" type="button" class="btn btn-secondary ml-3" @click="load">{{ t('common.refresh') }}</button>
    </div>
    <div v-else class="space-y-5 text-sm text-gray-700 dark:text-gray-200">
      <div class="flex gap-6 border-b border-gray-200 dark:border-dark-600">
        <button v-for="tab in ['settings', 'report', 'coverage']" :key="tab" type="button"
          class="border-b-2 pb-2 font-medium" :aria-pressed="active === tab"
          :class="active === tab ? 'border-primary-500 text-primary-600 dark:text-primary-400' : 'border-transparent text-gray-500'"
          @click="active = tab">{{ label(tab) }}</button>
      </div>
      <fieldset v-show="active === 'settings'" class="space-y-5" :disabled="saving">
        <div class="space-y-3">
          <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
            <label v-for="mode in modes" :key="mode" class="flex cursor-pointer items-center justify-center gap-2 rounded-xl border px-2 py-3 font-medium"
              :class="config.mode === mode ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300' : 'border-gray-200 dark:border-dark-600'">
              <input v-model="config.mode" type="radio" name="dsh-mode" :value="mode" class="accent-primary-600" />
              {{ label(mode) }}
            </label>
          </div>
          <p class="text-xs leading-5" :class="config.mode === 'overflow' ? 'text-amber-600' : 'text-gray-500 dark:text-gray-400'">
            {{ label(config.mode + 'Hint') }}
          </p>
        </div>
        <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <label class="block max-w-xs font-medium">{{ label('maxOutputTokens') }}
            <input v-model.number="config.max_output_tokens" type="number" min="0" max="262144" step="1024"
              class="input mt-1.5 w-full" />
          </label>
          <p class="mt-2 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ label('maxOutputTokensHint') }}</p>
        </div>
        <template v-if="config.mode !== 'off'">
          <div>
            <div class="grid gap-4 sm:grid-cols-3">
              <label>{{ label('threshold') }}
                <select v-model.number="config.threshold_mb" class="input mt-1.5 w-full">
                  <option v-for="n in [5,6,7,8,10]" :key="n" :value="n">{{ n }} MiB</option>
                </select>
              </label>
              <template v-if="config.mode !== 'overflow'">
                <label>{{ label('ratio') }}
                  <select v-model.number="config.retain_percent" class="input mt-1.5 w-full">
                    <option v-for="n in [10,16,20,25]" :key="n" :value="n">{{ n }}%</option>
                  </select>
                </label>
                <label>{{ label('cap') }}
                  <select v-model.number="config.max_retain_kb" class="input mt-1.5 w-full">
                    <option v-for="n in [256,512,1024,2048]" :key="n" :value="n">{{ n >= 1024 ? n / 1024 + ' MiB' : n + ' KiB' }}</option>
                  </select>
                </label>
              </template>
            </div>
            <p v-if="config.mode !== 'overflow'" class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ label('budget') }}</p>
          </div>
          <fieldset class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-600">
            <div class="flex flex-wrap items-center gap-4">
              <span class="font-medium">{{ label('scope') }}</span>
              <label v-for="all in [false,true]" :key="String(all)" class="flex items-center gap-2">
                <input v-model="config.all_users" type="radio" name="dsh-scope" :value="all" class="accent-primary-600" />
                {{ label(all ? 'all' : 'selected') }}
              </label>
            </div>
            <UserSelector v-if="!config.all_users" v-model="config.user_ids" />
            <p v-if="missingUser" role="status" class="text-xs text-amber-600">{{ label('choose') }}</p>
          </fieldset>
        </template>
        <div class="flex items-center justify-between gap-3 rounded-xl bg-gray-50 p-4 dark:bg-dark-700">
          <div>
            <div class="font-medium">{{ label('track') }}</div>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ label('privacy') }}</p>
          </div>
          <span v-if="config.mode === 'shadow'" class="text-primary-600">{{ label('required') }}</span>
          <Toggle v-else v-model="config.statistics" :aria-label="label('track')" />
        </div>
      </fieldset>
      <section v-if="active !== 'settings'" class="space-y-4">
        <div class="flex items-center justify-between gap-3">
          <span class="text-gray-500">{{ stats === null ? label('unavailable') : stats.since ?
            t('admin.groups.dsh.since', { date: new Date(stats.since).toLocaleString() }) : label('empty') }}</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="refreshing" @click="refresh">{{ t('common.refresh') }}</button>
        </div>
        <template v-if="stats?.since">
          <div v-if="active === 'coverage'" class="flex items-center gap-2">
            <button v-for="scope in ['shadow', 'enhanced']" :key="scope" type="button"
              class="btn btn-sm" :class="scope === coverageMode ? 'btn-primary' : 'btn-secondary'"
              :aria-pressed="scope === coverageMode" @click="coverageMode = scope">{{ label(scope) }}</button>
          </div>
          <dl class="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <div v-for="key in active === 'coverage' ? coverageMetrics : metrics" :key="key" class="rounded-xl border border-gray-200 p-3 dark:border-dark-600">
              <dt class="text-xs text-gray-500 dark:text-gray-400">{{ key.startsWith('version:') ? key.slice(8) : label(key) }}</dt>
              <dd class="mt-1 text-lg font-semibold tabular-nums">{{ metric(key) }}</dd>
            </div>
          </dl>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ label(active === 'coverage' ? 'coverageHint' : 'accounting') }}</p>
        </template>
      </section>
    </div>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
      <button v-if="active === 'settings'" type="button" class="btn btn-primary" :disabled="!config || saving || missingUser" @click="save">
        {{ t(saving ? 'common.saving' : 'common.save') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminGroup } from '@/types'
import { adminAPI } from '@/api/admin'
import type { DSHConfig, DSHSettings } from '@/api/admin/groups'
import { useAppStore } from '@/stores/app'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import UserSelector from '@/views/admin/settings/OpenAIFastPolicyUserSelector.vue'

const props = defineProps<{ group: AdminGroup }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const app = useAppStore()
const label = (key: string) => t('admin.groups.dsh.' + key)
const title = computed(() => label('title') + ' · ' + props.group.name)
const modes = ['off', 'shadow', 'overflow', 'enhanced'] as const
const active = ref('settings')
const config = ref<DSHConfig>()
const stats = ref<DSHSettings['stats']>(null)
const saving = ref(false)
const refreshing = ref(false)
const loadError = ref(false)
const missingUser = computed(() => config.value && config.value.mode !== 'off' &&
  !config.value.all_users && !config.value.user_ids.length)
const coverageMode = ref('shadow')
const metrics = ['triggered', 'confirmed', 'rate', 'triggered_enhanced', 'triggered_fallback', 'confirmed_enhanced', 'fallback', 'confirmed_fallback',
  'before_bytes', 'summary_bytes', 'retry_bytes', 'net', 'retained_bytes', 'actual_share',
  'summary_tokens', 'summaries', 'failed_attempts', 'skipped_unsafe', 'skipped_mismatch']
// 2026-12-23 coder(lq): 同一分组保留历史计数。旧版固定桶与同名的新版本合并显示，不重复累计。
const legacyVersions: Record<string, string> = {
  rc2: '0.3.0-rc.2', rc3: '0.3.0-rc.3', rc4: '0.3.0-rc.4', v021rc5: '0.2.1-rc.5'
}
const versions = computed(() => {
  const prefix = coverageMode.value + '_'
  const counts: Record<string, number> = {}
  for (const [field, count] of Object.entries(stats.value ?? {})) {
    if (!field.startsWith(prefix)) continue
    const name = field.slice(prefix.length)
    const key = legacyVersions[name] ? 'version:' + legacyVersions[name] : name
    if (key.startsWith('version:')) counts[key] = (counts[key] ?? 0) + Number(count)
  }
  return counts
})
const coverageMetrics = computed(() => ['large', 'eligible', 'eligible_rate', 'native', 'native_tool', 'native_budget', 'native_range',
  'large_bytes', 'estimated_bytes', 'estimated_share',
  'tools', 'thinking', 'chat', 'messages_other',
  'skip_protocol', 'skip_version', 'skip_model', 'skip_session', 'skip_active_tool', 'skip_last',
  'skip_short', 'skip_unsafe', 'skip_budget', 'skip_invalid', 'skip_cooldown', 'skip_started', 'skip_redis',
  ...Object.keys(versions.value).sort((a, b) => versions.value[b] - versions.value[a]), 'v021', 'other'
].filter(key => !(key.startsWith('skip_') || ['v021', 'other'].includes(key)) || Number(stats.value?.[coverageMode.value + '_' + key]) > 0))

function metric(key: string) {
  const prefix = active.value === 'coverage' ? coverageMode.value + '_' : ''
  const value = (name: string) => Number(stats.value?.[prefix + name] || 0)
  const percent = (num: string, base: string) => value(base) ? (100 * value(num) / value(base)).toFixed(1) + '%' : '—'
  if (key.startsWith('version:')) return versions.value[key].toLocaleString()
  if (key === 'eligible_rate') {
    const total = value('large')
    return total ? (100 * (value('eligible') + value('native')) / total).toFixed(1) + '%' : '—'
  }
  if (key === 'estimated_share') return percent('estimated_bytes', 'history_bytes')
  if (key === 'actual_share') return percent('enhanced_retained_bytes', 'retained_history_bytes')
  if (key === 'rate') return percent('confirmed', 'triggered')
  const n = key === 'net' ? value('before_bytes') - value('summary_bytes') - value('retry_bytes') : value(key)
  return key === 'net' || key.endsWith('_bytes') ? (n / 1048576).toFixed(2) + ' MiB' : n.toLocaleString()
}

async function load() {
  loadError.value = false
  try {
    const result = await adminAPI.groups.getDSHConfig(props.group.id)
    config.value = result.config
    coverageMode.value = result.config.mode === 'enhanced' ? 'enhanced' : 'shadow'
    stats.value = result.stats
  } catch {
    loadError.value = true
  }
}

async function refresh() {
  refreshing.value = true
  try {
    stats.value = (await adminAPI.groups.getDSHConfig(props.group.id)).stats
  } catch {
    stats.value = null
  } finally {
    refreshing.value = false
  }
}

function close() {
  if (!saving.value) emit('close')
}

async function save() {
  if (!config.value || saving.value || missingUser.value) return
  saving.value = true
  try {
    await adminAPI.groups.saveDSHConfig(props.group.id, {
      ...config.value,
      statistics: config.value.mode === 'shadow' || config.value.statistics,
      user_ids: config.value.all_users ? [] : config.value.user_ids
    })
    app.showSuccess(label('saved'))
    emit('close')
  } catch {
    app.showError(t('admin.groups.failedToSave'))
  } finally {
    saving.value = false
  }
}
onMounted(load)
</script>
