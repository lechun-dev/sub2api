import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AdminGroup } from '@/types'
import GroupDSHModal from '../GroupDSHModal.vue'

const groups = vi.hoisted(() => ({ getDSHConfig: vi.fn(), saveDSHConfig: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

const config = {
  mode: 'off', threshold_mb: 8, retain_percent: 16, max_retain_kb: 1024,
  max_output_tokens: 0,
  all_users: false, user_ids: [], statistics: true
}

async function open() {
  const wrapper = mount(GroupDSHModal, {
    props: { group: { id: 42, name: 'example', platform: 'deepseek' } as AdminGroup },
    global: { stubs: {
      BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
      UserSelector: { template: `<button class="pick" @click="$emit('update:modelValue', [23])">pick</button>` }
    } }
  })
  await flushPromises()
  return wrapper
}

describe('GroupDSHModal', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    groups.getDSHConfig.mockResolvedValue({ config: { ...config }, stats: null })
  })

  it('starts off and requires an explicit rollout before saving enhanced settings', async () => {
    const w = await open()
    expect(groups.getDSHConfig).toHaveBeenCalledWith(42)
    expect(w.findAll('select')).toHaveLength(0)
    await w.get('input[value="enhanced"]').setValue()
    expect(w.get('.btn-primary').attributes('disabled')).toBeDefined()
    await w.get('.pick').trigger('click')
    await w.findAll('select')[0].setValue('7')
    await w.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(groups.saveDSHConfig).toHaveBeenCalledWith(42, { ...config, mode: 'enhanced', threshold_mb: 7, user_ids: [23] })
    expect(w.emitted('close')).toBeTruthy()
  })

  it('does not reset edits when refreshing statistics; displays negative savings', async () => {
    const w = await open()
    await w.get('input[value="overflow"]').setValue()
    await w.findAll('button')[1].trigger('click')
    groups.getDSHConfig.mockResolvedValueOnce({ config, stats: { since: '2026-12-22', before_bytes: '1048576', summary_bytes: '1048576', retry_bytes: '1048576' } })
    await w.get('.btn-sm').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('-1.00 MiB')
    await w.findAll('button')[0].trigger('click')
    expect(w.findAll('select')).toHaveLength(1)
  })

  it('does not overwrite the policy when loading fails', async () => {
    groups.getDSHConfig.mockRejectedValueOnce(new Error('offline'))
    const w = await open()
    expect(w.get('.btn-primary').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('admin.groups.dsh.failed')
  })

  it('keeps observation separate from actual compaction and enables its counters', async () => {
    groups.getDSHConfig.mockResolvedValueOnce({
      config: { ...config, statistics: false },
      stats: {
        since: '2026-12-22', shadow_large: '10', shadow_eligible: '3',
        shadow_estimated_bytes: '1024', shadow_history_bytes: '8192',
        enhanced_large: '60', enhanced_eligible: '30'
      }
    })
    const w = await open()
    await w.get('input[value="shadow"]').setValue()
    expect(w.findAll('select')).toHaveLength(3)
    expect(w.get('.btn-primary').attributes('disabled')).toBeDefined()
    await w.get('.pick').trigger('click')
    await w.findAll('button')[2].trigger('click')
    expect(w.text()).toContain('30.0%')
    expect(w.text()).toContain('12.5%')
    await w.findAll('button[aria-pressed]')[4].trigger('click')
    expect(w.text()).toContain('50.0%')
    expect(w.text()).not.toContain('30.0%')
    await w.findAll('button')[0].trigger('click')
    await w.get('.btn-primary').trigger('click')
    await flushPromises()
    expect(groups.saveDSHConfig).toHaveBeenCalledWith(42, { ...config, mode: 'shadow', user_ids: [23] })
  })

  it('includes native fallbacks in coverage and merges version counts without losing legacy skips', async () => {
    groups.getDSHConfig.mockResolvedValueOnce({
      config: { ...config, mode: 'enhanced' },
      stats: {
        since: '2026-12-23', enhanced_large: '10', enhanced_eligible: '2',
        enhanced_native: '5', enhanced_native_tool: '4', enhanced_native_range: '1',
        enhanced_rc4: '2', 'enhanced_version:0.3.0-rc.4': '1',
        'enhanced_version:0.2.0-rc.2': '6', 'enhanced_version:0.4.0': '1',
        enhanced_skip_version: '2', enhanced_skip_active_tool: '1',
        triggered_fallback: '5', triggered_enhanced: '2'
      }
    })
    const w = await open()
    await w.findAll('button')[2].trigger('click')
    const cells = () => Object.fromEntries(w.findAll('dl > div').map(el => [el.get('dt').text(), el.get('dd').text()]))
    expect(cells()).toMatchObject({
      'admin.groups.dsh.eligible_rate': '70.0%', 'admin.groups.dsh.native_tool': '4',
      'admin.groups.dsh.skip_version': '2', '0.3.0-rc.4': '3', '0.2.0-rc.2': '6', '0.4.0': '1'
    })
    await w.findAll('button[aria-pressed]')[3].trigger('click')
    expect(w.text()).not.toContain('0.2.0-rc.2')
    await w.findAll('button')[1].trigger('click')
    expect(cells()).toMatchObject({ 'admin.groups.dsh.triggered_fallback': '5', 'admin.groups.dsh.triggered_enhanced': '2' })
  })
})
