import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaModelPricingTable from '../PlazaModelPricingTable.vue'
import type { PlazaModel } from '@/api/modelPlaza'

const i18nState = vi.hoisted(() => ({ interpolate: false }))
const { copyToClipboard } = vi.hoisted(() => ({
  copyToClipboard: vi.fn().mockResolvedValue(true)
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      // 默认只回传 key;个别用例打开 interpolate 以核对插值参数
      t: (key: string, params?: Record<string, unknown>) =>
        i18nState.interpolate && params ? `${key}|${JSON.stringify(params)}` : key
    })
  }
})

function tokenModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'claude-sonnet',
    platform: 'anthropic',
    pricing: {
      billing_mode: 'token',
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_read_price: 3e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    },
    official_pricing: {
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_write_1h_price: 6e-6,
      cache_read_price: 3e-7
    },
    ...overrides
  }
}

function mountTable(
  models: PlazaModel[],
  rateMultiplier: number,
  userRateMultiplier?: number | null,
  extraProps?: {
    imageRateIndependent?: boolean
    imageRateMultiplier?: number | null
    videoRateIndependent?: boolean
    videoRateMultiplier?: number | null
    peakWindow?: string
    peakRateMultiplier?: number | null
    fxRate?: number | null
  }
) {
  return mount(PlazaModelPricingTable, {
    props: { models, rateMultiplier, userRateMultiplier: userRateMultiplier ?? null, ...extraProps }
  })
}

describe('PlazaModelPricingTable', () => {
  it('copies the exact model ID from the clicked pricing row', async () => {
    const model = tokenModel({
      name: 'provider/Model-v2',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 0.5 }]
      }
    })
    const wrapper = mountTable([tokenModel(), model], 1)
    const rows = wrapper.findAll('tbody tr').filter(row => row.text().includes(model.name))
    expect(rows).toHaveLength(2)

    for (const row of rows) {
      const button = row.get('button[aria-label="modelPlaza.table.copyModelId"]')
      await button.trigger('click')
    }

    expect(copyToClipboard.mock.calls).toEqual([[model.name], [model.name]])
    wrapper.unmount()
  })

  it.each([false, true])('shows independent 12h prices without a 1h label (intervals=%s)', (intervals) => {
    const model = tokenModel({ name: 'gpt-6-luna', platform: 'openai' })
    model.pricing!.cache_write_price = null
    model.pricing!.cache_write_12h_price = 2e-6
    model.pricing!.cache_read_price = null
    model.official_pricing = { input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_write_12h_price: 4e-6, cache_read_price: null }
    if (intervals) {
      model.pricing!.intervals = [{ min_tokens: 0, max_tokens: null, input_price: null, output_price: null, cache_write_price: null, cache_write_12h_price: 2e-6, cache_read_price: null, per_request_price: null }]
      model.official_pricing.intervals = [{ min_tokens: 0, max_tokens: null, input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_write_12h_price: 4e-6, cache_read_price: null, per_request_price: null }]
    }
    const wrapper = mountTable([model], 0.5)
    try {
      expect(wrapper.text()).toContain('(12h ¥1.00)')
      expect(wrapper.text()).toContain('(12h $4.00)')
      expect(wrapper.text()).not.toContain('(1h')
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    { enabled: true, multiplier: 1, userRate: 0.05, expected: 1 },
    { enabled: true, multiplier: 0.5, userRate: null, expected: 0.5 },
    { enabled: true, multiplier: 0, userRate: 0.05, expected: 0 },
    { enabled: true, multiplier: -1, userRate: null, expected: 0 },
    { enabled: false, multiplier: 1, userRate: 0.05, expected: 0.05 },
    { enabled: false, multiplier: 1, userRate: null, expected: 0.15 }
  ])('uses the video billing multiplier $expected when independent=$enabled', (tc) => {
    const model = tokenModel({ name: 'video-test', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 2
    const wrapper = mountTable([model], 0.15, tc.userRate, {
      imageRateIndependent: true,
      imageRateMultiplier: 9,
      videoRateIndependent: tc.enabled,
      videoRateMultiplier: tc.multiplier
    })
    try {
      expect(wrapper.text()).toContain(`¥${(2 * tc.expected).toFixed(2)}`)
      // CUSTOM: 按次/视频计费与官方 token 价不可比,折扣列为「—」
      const rateCell = wrapper.findAll('tbody tr td').at(-1)!
      expect(rateCell.text()).toBe('—')
    } finally {
      wrapper.unmount()
    }
  })

  it('applies video independent rates to resolution tiers', () => {
    const model = tokenModel({ name: 'video-tier-test', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.intervals = [{
      min_tokens: 0, max_tokens: null, tier_label: '720p',
      input_price: null, output_price: null, cache_write_price: null,
      cache_read_price: null, per_request_price: 2
    }]
    const wrapper = mountTable([model], 0.15, 0.05, {
      videoRateIndependent: true, videoRateMultiplier: 0.5
    })
    expect(wrapper.text()).toContain('720p')
    expect(wrapper.text()).toContain('¥1.00')
    wrapper.unmount()
  })

  it('视频分档:按分辨率分列,普通与带参考视频各一行,缺的档位显示 -,单价最多 4 位小数', () => {
    const model = tokenModel({ name: 'seedance-2.0', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 0.7091
    const tier = (tier_label: string, per_request_price: number) => ({
      min_tokens: 0, max_tokens: null, tier_label,
      input_price: null, output_price: null, cache_write_price: null,
      cache_read_price: null, per_request_price
    })
    model.pricing!.intervals = [
      tier('720p', 1), tier('1080p', 2.5), tier('4k', 5),
      tier('480p-ref', 0.794191), tier('720p-ref', 1.21), tier('4k-ref', 6.22)
    ]
    const wrapper = mountTable([model], 0.75)
    const grid = wrapper.get('[data-test="plaza-video-tiers"]')
    const cells = grid.findAll(':scope > span').map((cell) => cell.text())
    expect(cells).toEqual([
      'modelPlaza.table.perUnitSecond', '480p', '720p', '1080p', '4k',
      'modelPlaza.table.plainVideo', '¥0.5318', '¥0.75', '¥1.875', '¥3.75',
      'modelPlaza.table.withRefVideo', '¥0.5956', '¥0.9075', '-', '¥4.665'
    ])
    wrapper.unmount()
  })

  it('视频单一价格保持原样,不显示分档', () => {
    const model = tokenModel({ name: 'video-single', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 0.75
    const wrapper = mountTable([model], 1)
    expect(wrapper.find('[data-test="plaza-video-tiers"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('¥0.75')
    wrapper.unmount()
  })

  it('倍率为 1 时本站价(¥/1M)等于渠道单价原值,官方价保持 $,价格保底 2 位小数', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const text = wrapper.text()
    // 本站价(余额单位 ¥)
    expect(text).toContain('¥3.00')
    expect(text).toContain('¥15.00')
    // 缓存写 / 读(超过 2 位小数原样保留)
    expect(text).toContain('¥3.75')
    expect(text).toContain('¥0.30')
    // 官方价仍为 $
    expect(text).toContain('$3.00')
    expect(text).toContain('$15.00')
    // CUSTOM: 相比官方价 = 1 − (¥1 = $1) ÷ 6.8 ≈ -85%
    expect(wrapper.findAll('tbody tr td').at(-1)!.text()).toBe('-85%')
  })

  it('表头:本站价单位为 ¥ / 1M token,官方价单位为 $ / 1M token,末列为「相比官方价」', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const head = wrapper.find('thead').text()
    expect(head).toContain('modelPlaza.table.paidUnitPerMillion')
    expect(head).toContain('modelPlaza.table.officialUnitPerMillion')
    expect(head).toContain('modelPlaza.table.vsOfficial')
    expect(head).not.toContain('modelPlaza.table.priceRatio')
    expect(head).not.toContain('modelPlaza.table.unitPerMillion')
  })

  it('shows all configured reasoning multipliers in level order', () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 3, none: 0.5, high: 1.5 }
    const wrapper = mountTable([model], 1)

    const badges = wrapper.findAll('[data-reasoning-effort]')
    expect(badges.map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['none', 'high', 'max'])
    expect(badges.every(badge => badge.attributes('title') === 'modelPlaza.table.reasoningMultiplierHint')).toBe(true)
    expect(wrapper.text()).toContain('modelPlaza.table.reasoningMultiplierBadge')
  })

  it('does not show automatic reasoning charges for an unconfigured Fable model', () => {
    const wrapper = mountTable([tokenModel({ name: 'claude-fable-5-1' })], 1)
    expect(wrapper.find('[data-reasoning-effort]').exists()).toBe(false)
  })

  it('omits invalid or unsupported multipliers from display', () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 0, high: Infinity, unknown: 2, low: 1 }
    const wrapper = mountTable([model], 1)
    expect(wrapper.findAll('[data-reasoning-effort]').map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['low'])
  })

  it('倍率 ≠ 1 时价格列为折后实付价,官方价列保持原价', () => {
    const wrapper = mountTable([tokenModel()], 0.5)
    const text = wrapper.text()
    // 实付 = 3 × 0.5 / 15 × 0.5
    expect(text).toContain('¥1.50')
    expect(text).toContain('¥7.50')
    // 官方价原值仍在(官方列不乘倍率,保持 $)
    expect(text).toContain('$3.00')
    expect(text).toContain('$15.00')
    // 1 − 0.5 ÷ 6.8 ≈ 92.6% → -93%;悬停给换算依据
    const rateCell = wrapper.findAll('tbody tr td').at(-1)!
    expect(rateCell.text()).toBe('-93%')
    expect(rateCell.find('[title]').attributes('title')).toBe('modelPlaza.table.discountBasis')
  })

  it('旧后端(模型行无倍率字段):用户专属倍率覆盖分组倍率,并划线展示公开折扣', () => {
    const wrapper = mountTable([tokenModel()], 1, 0.8)
    const text = wrapper.text()
    // 实付按 0.8:3 × 0.8 = 2.4
    expect(text).toContain('¥2.40')
    expect(text).toContain('¥12.00')
    // 折扣列:公开折扣(1 − 1/6.8)划线 + 专属折扣(1 − 0.8/6.8)
    const struck = wrapper.find('[data-testid="plaza-discount-public"]')
    expect(struck.exists()).toBe(true)
    expect(struck.classes()).toContain('line-through')
    expect(struck.text()).toBe('-85%')
    expect(wrapper.get('[data-testid="plaza-discount"]').findAll('span').map((span) => span.text())).toEqual(['-85%', '-88%'])
  })

  it('模型按官方输出价从高到低排序,无官方价的排最后', () => {
    const expensive = tokenModel({
      name: 'model-expensive',
      official_pricing: {
        input_price: 1e-5,
        output_price: 7.5e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const cheap = tokenModel({
      name: 'model-cheap',
      official_pricing: {
        input_price: 1e-6,
        output_price: 5e-6,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const noOfficial = tokenModel({ name: 'model-no-official', official_pricing: null })

    const wrapper = mountTable([cheap, noOfficial, expensive], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names).toEqual(['model-expensive', 'model-cheap', 'model-no-official'])
  })

  it('官方输出价相同时按模型名降序(新版本号在前)', () => {
    const older = tokenModel({ name: 'gpt-5.5' })
    const newer = tokenModel({ name: 'gpt-5.6-sol' })

    const wrapper = mountTable([older, newer], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names).toEqual(['gpt-5.6-sol', 'gpt-5.5'])
  })

  it('按图片/按次计费的模型沉到末尾,不与 token 模型按官方价混排', () => {
    // 官方输出价 $10,介于下面两个 token 模型之间,但因计费模式不同应排最后
    const image = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.002,
        intervals: []
      },
      official_pricing: {
        input_price: 5e-6,
        output_price: 1e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: 1.25e-6
      }
    })
    const pricier = tokenModel({
      name: 'gpt-5.6-terra',
      official_pricing: {
        input_price: 2.5e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const cheaper = tokenModel({
      name: 'gpt-5.6-luna',
      official_pricing: {
        input_price: 1e-6,
        output_price: 6e-6,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })

    const wrapper = mountTable([pricier, image, cheaper], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names[0]).toBe('gpt-5.6-terra')
    expect(names[1]).toBe('gpt-5.6-luna')
    // 首列含「按图片计费」徽章文本,只断言模型名
    expect(names[2]).toContain('gpt-image-2')
  })

  it('两级表头:实付区与官方区各拆输入/输出/缓存列', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.paidPrice')
    expect(text).toContain('modelPlaza.table.officialPrice')
    // token 行:模型 + 实付 3 列 + 官方 3 列 + 倍率
    expect(wrapper.findAll('tbody td:not(.pz-context)')).toHaveLength(8)
  })

  it('官方价包含 1h 缓存写入价;official_pricing 为 null 时官方三列显示 -', () => {
    const withOfficial = mountTable([tokenModel()], 1)
    expect(withOfficial.text()).toContain('$6.00')
    expect(withOfficial.text()).toContain('(1h')

    const withoutOfficial = mountTable([tokenModel({ official_pricing: null })], 1)
    const cells = withoutOfficial.findAll('tbody td:not(.pz-context)')
    // 官方 输入/输出/缓存 三列均为 -
    expect(cells[4].text().trim()).toBe('-')
    expect(cells[5].text().trim()).toBe('-')
    expect(cells[6].text().trim()).toBe('-')
  })

  it('实付价分别展示自定义 5m 与 1h 缓存写入价', () => {
    const model = tokenModel()
    model.pricing!.cache_write_1h_price = 7e-6

    const wrapper = mountTable([model], 1)
    expect(wrapper.text()).toContain('¥3.75')
    expect(wrapper.text()).toContain('¥7.00')
    expect(wrapper.text()).toContain('(1h')
  })

  it('per_request 模型按单次价 × 倍率展示,官方价列显示 -', () => {
    const model = tokenModel({
      name: 'search-tool',
      pricing: {
        billing_mode: 'per_request',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.04,
        intervals: []
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()
    // 0.04 × 0.5 = 0.02,scale=1
    expect(text).toContain('¥0.02')
    expect(text).toContain('modelPlaza.table.perRequest')
    // 单位后缀跟在价格后(按次 → / 次)
    expect(text).toContain('modelPlaza.table.perUnitRequest')
  })

  it('token 模型阶梯定价内联进输入/输出列,按倍率折算', () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 3e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: 200000,
            tier_label: '',
            input_price: 3e-6,
            output_price: 1.5e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          },
          {
            min_tokens: 200000,
            max_tokens: null,
            tier_label: '',
            input_price: 6e-6,
            output_price: 3e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          }
        ]
      }
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()
    // 区间标签按 token 数生成
    expect(text).toContain('≤200K')
    expect(text).toContain('>200K')
    // 折后:输入 1.5 / 3,输出 7.5 / 15
    expect(text).toContain('¥1.50')
    expect(text).toContain('¥7.50')
    expect(text).toContain('¥15.00')
  })

  it('仅配置区间倍率时按基础价格展示 input/output/cache 各档价格', () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 10e-6,
        output_price: 50e-6,
        cache_write_price: 12.5e-6,
        cache_write_1h_price: 12.5e-6,
        cache_read_price: 2e-6,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [{
          min_tokens: 272000,
          max_tokens: null,
          tier_label: '>272K',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_write_1h_price: null,
          cache_read_price: null,
          input_multiplier: 2,
          output_multiplier: 1.5,
          cache_write_multiplier: 2,
          cache_read_multiplier: 2,
          per_request_price: null
        }]
      },
      official_pricing: null
    })

    const text = mountTable([model], 1).text()
    expect(text).toContain('¥20.00')
    expect(text).toContain('¥75.00')
    expect(text).toContain('¥25.00')
    expect(text).toContain('¥4.00')
    model.pricing!.intervals.unshift({
      ...model.pricing!.intervals[0], min_tokens: 0, max_tokens: 272000,
      tier_label: '<=272K', cache_write_multiplier: null, cache_read_multiplier: null
    })
    const cells = mountTable([model], 1).findAll('tbody td:not(.pz-context)')
    expect(cells[3].text()).toContain('¥12.50')
    expect(cells[3].text()).toContain('¥2.00')
    expect(cells[3].text()).toContain('¥25.00')
    expect(cells[3].text()).toContain('¥4.00')
  })

  it('生图独立倍率开启时,按图价格 × 独立倍率,不乘分组倍率;倍率列展示独立倍率', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1, null, {
      imageRateIndependent: true,
      imageRateMultiplier: 1
    })
    const text = wrapper.text()
    // 0.02 × 1(独立倍率),而非 0.02 × 0.1
    expect(text).toContain('¥0.02')
    expect(text).not.toContain('¥0.002')
    // 按图计费与官方 token 价不可比,折扣列为「—」
    const rateCell = wrapper.findAll('tbody tr td').at(-1)!
    expect(rateCell.text()).toBe('—')
  })

  it('生图独立倍率关闭时,按图价格仍乘分组/专属生效倍率', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.2,
        intervals: []
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1, null, { imageRateIndependent: false })
    const text = wrapper.text()
    expect(text).toContain('¥0.02')
    const rateCell = wrapper.findAll('tbody tr td').at(-1)!
    expect(rateCell.text()).toBe('—')
  })

  it('按图模型主行展示阶梯芯片,不把 image_output_price(每 token)当按次价', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        // 每 token 图片输出价:不应被当作按次单价展示
        image_output_price: 3e-5,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.01
          },
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '2K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1)
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.perImage')
    // 芯片:1K $0.001 / 2K $0.002,单位后缀内嵌(按图 → / 张)
    expect(text).toContain('1K')
    expect(text).toContain('¥0.001')
    expect(text).toContain('2K')
    expect(text).toContain('¥0.002')
    expect(text).toContain('modelPlaza.table.perUnitImage')
    // 旧 bug:image_output_price × 0.1 = 0.000003 被当按次价
    expect(text).not.toContain('¥0.000003')
  })

  it('Composite 分组中相同模型名按具体平台分别展示徽章', () => {
    const anthropic = tokenModel({ name: 'shared-model', platform: 'anthropic' })
    const openai = tokenModel({ name: 'shared-model', platform: 'openai' })
    const wrapper = mount(PlazaModelPricingTable, {
      props: {
        models: [anthropic, openai],
        platform: 'composite',
        rateMultiplier: 1
      }
    })

    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows.map((row) => row.find('td').text())).toEqual([
      'shared-modelAnthropic',
      'shared-modelOpenAI'
    ])
    expect(wrapper.text()).toContain('Anthropic')
    expect(wrapper.text()).toContain('OpenAI')
  })
})

describe('PlazaModelPricingTable 长上下文阶梯', () => {
  function ladderIntervals() {
    return [
      {
        min_tokens: 0,
        max_tokens: 272000,
        tier_label: '≤272K',
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        per_request_price: null
      },
      {
        min_tokens: 272000,
        max_tokens: null,
        tier_label: '>272K',
        input_price: 1e-5,
        output_price: 4.5e-5,
        cache_write_price: 1.25e-5,
        cache_read_price: 1e-6,
        per_request_price: null
      }
    ]
  }

  function ladderModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
    return tokenModel({
      name: 'gpt-5.6-sol',
      platform: 'openai',
      pricing: {
        billing_mode: 'token',
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: ladderIntervals()
      },
      official_pricing: {
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        intervals: ladderIntervals()
      },
      long_context_basis: 'whole_request',
      ...overrides
    })
  }

  it.each([false, true])('输入表头与价格左对齐，上下文使用独立列（阶梯=%s）', (tiered) => {
    const wrapper = mountTable([tiered ? ladderModel() : tokenModel()], 0.5)
    const headers = wrapper.findAll('thead tr')[1].findAll('th:not(.pz-context)')
    const cells = wrapper.findAll('tbody td:not(.pz-context)')
    for (const [headerIndex, cellIndex] of [[0, 1], [3, 4]]) {
      expect(headers[headerIndex].text()).toBe('modelPlaza.table.input')
      expect(headers[headerIndex].attributes('scope')).toBe('col')
      expect(headers[headerIndex].classes()).toContain('text-left')
      expect(cells[cellIndex].classes()).toContain('text-left')
      expect(cells[cellIndex].text()).not.toContain('272K')
    }
    expect(wrapper.findAll('tbody .pz-context')).toHaveLength(tiered ? 2 : 0)
    for (const context of wrapper.findAll('tbody .pz-context')) {
      expect(context.text()).toContain('≤272K')
      expect(context.text()).toContain('>272K')
      expect(context.text()).not.toMatch(/[¥$]/)
    }
    expect(wrapper.findAll('thead tr')[0].findAll('th').slice(1, 3).map(h => h.attributes('colspan'))).toEqual(tiered ? ['4', '4'] : ['3', '3'])
    wrapper.unmount()
  })

  it.each(['paid', 'official', 'both'])('仅有 %s 阶梯时，混合模型的表头和合并单元格保持列数一致', (side) => {
    const ladder = ladderModel()
    if (side === 'paid') ladder.official_pricing = tokenModel().official_pricing
    if (side === 'official') ladder.pricing = tokenModel().pricing
    const request = tokenModel({
      name: 'search-tool',
      pricing: { ...tokenModel().pricing!, billing_mode: 'per_request', per_request_price: 0.04 },
      official_pricing: null
    })
    const wrapper = mountTable([ladder, tokenModel(), request], 0.5)
    const expectedColumns = side === 'both' ? 10 : 9
    expect(wrapper.findAll('col')).toHaveLength(expectedColumns)
    for (const row of wrapper.findAll('tbody tr')) {
      expect(row.findAll('td').reduce((sum, cell) => sum + Number(cell.attributes('colspan') || 1), 0)).toBe(expectedColumns)
    }
    const requestRow = wrapper.findAll('tbody tr').find(row => row.text().includes('search-tool'))!
    expect(requestRow.find('td[colspan]').attributes('colspan')).toBe(side === 'official' ? '3' : '4')
    const flatRow = wrapper.findAll('tbody tr').find(row => row.text().includes('claude-sonnet'))!
    expect(flatRow.findAll('.pz-context').every(cell => cell.text() === '')).toBe(true)
    wrapper.unmount()
  })

  it('切换到无阶梯模型后移除上下文列，不遗留表头缩进', async () => {
    const wrapper = mountTable([ladderModel()], 1)
    expect(wrapper.findAll('col')).toHaveLength(10)
    await wrapper.setProps({ models: [tokenModel()] })
    expect(wrapper.findAll('col')).toHaveLength(8)
    expect(wrapper.findAll('.pz-context')).toHaveLength(0)
    wrapper.unmount()
  })

  it('实付缓存列按档分行并乘倍率,每档一行与输入/输出列对齐;档位标签独立成列', () => {
    const wrapper = mountTable([ladderModel()], 0.5)
    const cells = wrapper.findAll('tbody td:not(.pz-context)')
    const cacheCell = cells[3]
    const rows = cacheCell.findAll('.leading-5')
    expect(rows).toHaveLength(2)
    // 写 6.25 × 0.5 / 读 0.5 × 0.5;高档 12.5 × 0.5 / 1 × 0.5
    expect(rows[0].text()).toContain('modelPlaza.table.cacheWriteShort')
    expect(rows[0].text()).toContain('¥3.125')
    expect(rows[0].text()).toContain('¥0.25')
    expect(rows[1].text()).toContain('¥6.25')
    expect(rows[1].text()).toContain('¥0.50')
    // 上下文独立成列,输入/输出/缓存只显示价格并按行对齐
    expect(wrapper.findAll('tbody .pz-context')[0].text()).toContain('≤272K')
    expect(wrapper.findAll('tbody .pz-context')[0].text()).toContain('>272K')
    expect(cells[2].text()).not.toContain('272K')
    expect(cacheCell.text()).not.toContain('272K')
    expect(cells[1].findAll('.leading-5')).toHaveLength(2)
    expect(cells[2].findAll('.leading-5')).toHaveLength(2)
  })

  it('官方三列按 official_pricing.intervals 分档且不乘倍率,不内联 1h', () => {
    const wrapper = mountTable([ladderModel()], 0.5)
    const cells = wrapper.findAll('tbody td:not(.pz-context)')
    expect(wrapper.findAll('tbody .pz-context')[1].text()).toContain('≤272K')
    expect(cells[4].text()).toContain('$5.00')
    expect(wrapper.findAll('tbody .pz-context')[1].text()).toContain('>272K')
    expect(cells[4].text()).toContain('$10.00')
    expect(cells[5].text()).toContain('$30.00')
    expect(cells[5].text()).toContain('$45.00')
    expect(cells[6].text()).toContain('$6.25')
    expect(cells[6].text()).toContain('$12.50')
    expect(cells[6].text()).toContain('$1.00')
    expect(cells[6].text()).not.toContain('(1h')
  })

  it('整单计价的档位标签带 tooltip;边际计价在模型名旁加徽章并换用边际说明', () => {
    const whole = mountTable([ladderModel()], 1)
    const wholeLabels = whole.findAll('tbody td span[title="modelPlaza.table.tierHint"]')
    expect(wholeLabels.length).toBeGreaterThan(0)
    expect(whole.text()).not.toContain('modelPlaza.table.marginalBadge')

    const marginal = mountTable([ladderModel({ long_context_basis: 'marginal' })], 1)
    const marginalLabels = marginal.findAll('tbody td span[title="modelPlaza.table.tierHintMarginal"]')
    expect(marginalLabels.length).toBeGreaterThan(0)
    expect(marginal.findAll('tbody td:not(.pz-context)')[0].text()).toContain('modelPlaza.table.marginalBadge')
  })

  it('无标签的多档按区间生成统一形态(≤上限 / >下限),并按下限升序展示', () => {
    const model = ladderModel({
      pricing: {
        ...ladderModel().pricing!,
        // 故意乱序:展示必须按上下文从低到高
        intervals: [
          { ...ladderIntervals()[1], min_tokens: 1000000, tier_label: '' },
          { ...ladderIntervals()[0], min_tokens: 100000, max_tokens: 200000, tier_label: '' },
          { ...ladderIntervals()[0], max_tokens: 100000, tier_label: '' },
          { ...ladderIntervals()[1], min_tokens: 200000, max_tokens: 1000000, tier_label: '' }
        ]
      }
    })
    const rows = mountTable([model], 1).find('tbody .pz-context').findAll('.leading-5')
    expect(rows.map((r) => r.find('span[title]').text())).toEqual(['≤100K', '≤200K', '≤1M', '>1M'])
  })

  it('官方无 intervals 字段(旧响应)时官方列保持平价,实付无阶梯时缓存列保持两行', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const cells = wrapper.findAll('tbody td:not(.pz-context)')
    expect(cells[3].text()).toContain('modelPlaza.table.cacheWrite')
    expect(cells[3].text()).toContain('modelPlaza.table.cacheRead')
    expect(cells[3].findAll('.leading-5')).toHaveLength(0)
    expect(cells[6].text()).toContain('(1h')
  })
})

describe('PlazaModelPricingTable 分时计价', () => {
  function timePricedModel() {
    return tokenModel({
      name: 'deepseek-chat',
      platform: 'deepseek',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [
          { start_time: '00:30', end_time: '08:30:00', multiplier: 0.5 },
          { start_time: '18:00', end_time: '22:00', multiplier: 1.2 }
        ]
      }
    })
  }

  it('有分时倍率的模型展开为标准行 + 每时段一行,时段行价格与折扣均按时段价格计算', () => {
    const wrapper = mountTable([timePricedModel()], 0.8)
    const trs = wrapper.findAll('tbody tr')
    expect(trs).toHaveLength(3)

    // 标准行:输入 3 × 0.8
    const baseCells = trs[0].findAll('td')
    expect(baseCells[0].text()).toBe('deepseek-chat')
    expect(baseCells[1].text()).toContain('¥2.40')
    // 1 − 0.8 ÷ 6.8 → -88%
    expect(baseCells[7].text()).toBe('-88%')

    // 夜间时段行:输入 3 × 0.8 × 0.5,倍率 0.4x,标注时段不含时区
    const nightCells = trs[1].findAll('td')
    expect(nightCells[0].text()).toContain('deepseek-chat')
    expect(nightCells[0].text()).toContain('00:30–08:30')
    expect(nightCells[0].text()).not.toContain('Asia/Shanghai')
    // 时区只放在 tooltip 里(i18n mock 不做插值,这里只断言挂了说明)
    expect(nightCells[0].find('[title="modelPlaza.table.timePricingRowHint"]').exists()).toBe(true)
    expect(nightCells[1].text()).toContain('¥1.20')
    expect(nightCells[2].text()).toContain('¥6.00')
    expect(nightCells[3].text()).toContain('¥1.50')
    // 时段价格 = 0.4 × 官方价 → 1 − 0.4 ÷ 6.8 → -94%
    expect(nightCells[7].text()).toBe('-94%')

    // 晚高峰行:3 × 0.8 × 1.2 = 2.88,倍率 0.96x
    const peakCells = trs[2].findAll('td')
    expect(peakCells[0].text()).toContain('18:00–22:00')
    expect(peakCells[1].text()).toContain('¥2.88')
    // 1 − 0.96 ÷ 6.8 → -86%
    expect(peakCells[7].text()).toBe('-86%')

    // 官方列不受时段影响
    expect(nightCells[4].text()).toContain('$3.00')
  })

  it('仅工作日生效时时段行带工作日前缀,tooltip 换用周末回落文案', () => {
    const model = timePricedModel()
    model.time_pricing!.weekdays_only = true
    const wrapper = mountTable([model], 1)
    const trs = wrapper.findAll('tbody tr')
    expect(trs).toHaveLength(3)

    const nightCells = trs[1].findAll('td')
    expect(nightCells[0].text()).toContain('modelPlaza.table.timePricingWeekdays')
    expect(nightCells[0].text()).toContain('00:30–08:30')
    expect(nightCells[0].find('[title="modelPlaza.table.timePricingRowHintWeekdays"]').exists()).toBe(true)
    expect(nightCells[0].find('[title="modelPlaza.table.timePricingRowHint"]').exists()).toBe(false)
  })

  it('每日生效(无 weekdays_only)不渲染工作日前缀', () => {
    const wrapper = mountTable([timePricedModel()], 1)
    expect(wrapper.find('tbody').text()).not.toContain('modelPlaza.table.timePricingWeekdays')
    expect(wrapper.find('[title="modelPlaza.table.timePricingRowHint"]').exists()).toBe(true)
  })

  it('分组启用高峰倍率时时段行 tooltip 追加高峰披露,价格与倍率列保持不含高峰的口径', () => {
    const wrapper = mountTable([timePricedModel()], 0.8, null, {
      peakWindow: '14:00-18:00 (UTC+08:00)',
      peakRateMultiplier: 1.5
    })
    const nightCells = wrapper.findAll('tbody tr')[1].findAll('td')
    const title = nightCells[0].find('[title*="modelPlaza.table.timePricingRowHint"]').attributes('title')
    // CUSTOM: 高峰披露为「上浮 x%」,不出现倍率数字
    expect(title).toContain('modelPlaza.table.timePricingRowHintPeakUp')
    // 行内数字仍是 基础倍率 × 时段倍率(0.8 × 0.5),高峰只进披露不进价格
    expect(nightCells[1].text()).toContain('¥1.20')
    expect(nightCells[7].text()).toBe('-94%')
  })

  it('分组未启用高峰(peakWindow 缺省)时 tooltip 不含高峰披露', () => {
    const wrapper = mountTable([timePricedModel()], 1)
    const badge = wrapper.find('[title*="modelPlaza.table.timePricingRowHint"]')
    expect(badge.attributes('title')).not.toContain('modelPlaza.table.timePricingRowHintPeak')
  })

  it('无分时倍率时只有一行,不渲染时段标注', () => {
    const wrapper = mountTable([tokenModel()], 1)
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.find('[title*="modelPlaza.table.timePricingRowHint"]').exists()).toBe(false)
  })
})

describe('PlazaModelPricingTable 按模型倍率与相比官方价(CUSTOM)', () => {
  function discountCell(wrapper: ReturnType<typeof mountTable>, rowIndex = 0) {
    return wrapper.findAll('[data-testid="plaza-discount"]')[rowIndex]
  }

  it('模型单独倍率:本站价与折扣按该模型的倍率,而非分组倍率', () => {
    const special = tokenModel({ name: 'claude-opus-x', rate_multiplier: 2 })
    const normal = tokenModel({ name: 'claude-haiku-x', rate_multiplier: 1 })
    const wrapper = mountTable([special, normal], 1)
    const rows = wrapper.findAll('tbody tr')
    const specialRow = rows.find((row) => row.text().includes('claude-opus-x'))!
    const normalRow = rows.find((row) => row.text().includes('claude-haiku-x'))!
    // 3 × 2 / 15 × 2
    expect(specialRow.text()).toContain('¥6.00')
    expect(specialRow.text()).toContain('¥30.00')
    // 1 − 2 ÷ 6.8 ≈ 70.6% → -71%
    expect(specialRow.get('[data-testid="plaza-discount"]').text()).toBe('-71%')
    expect(normalRow.text()).toContain('¥3.00')
    expect(normalRow.get('[data-testid="plaza-discount"]').text()).toBe('-85%')
  })

  it('模型行专属倍率优先;没有专属倍率时模型单独倍率优先于分组专属倍率', () => {
    const exclusive = tokenModel({ name: 'm-exclusive', rate_multiplier: 1, user_rate_multiplier: 0.5 })
    const modelRate = tokenModel({ name: 'm-model-rate', rate_multiplier: 2 })
    // 分组级专属倍率 0.3 只在旧后端回退时使用,新后端行内已给出
    const wrapper = mountTable([exclusive, modelRate], 1, 0.3)
    const rows = wrapper.findAll('tbody tr')
    const exclusiveRow = rows.find((row) => row.text().includes('m-exclusive'))!
    const modelRateRow = rows.find((row) => row.text().includes('m-model-rate'))!
    expect(exclusiveRow.text()).toContain('¥1.50')
    expect(exclusiveRow.get('[data-testid="plaza-discount-public"]').text()).toBe('-85%')
    expect(exclusiveRow.get('[data-testid="plaza-discount"]').findAll('span').at(-1)!.text()).toBe('-93%')
    // 公开折扣在上、专属折扣在下(块级上下排列,不撑宽列)
    expect(exclusiveRow.get('[data-testid="plaza-discount"]').findAll('span').map((s) => s.classes('block'))).toEqual([true, true])
    expect(modelRateRow.text()).toContain('¥6.00')
    expect(modelRateRow.find('[data-testid="plaza-discount-public"]').exists()).toBe(false)
    expect(modelRateRow.get('[data-testid="plaza-discount"]').text()).toBe('-71%')
  })

  it('专属倍率与公开倍率相同时不划线', () => {
    const wrapper = mountTable([tokenModel({ rate_multiplier: 0.5, user_rate_multiplier: 0.5 })], 1)
    expect(wrapper.find('[data-testid="plaza-discount-public"]').exists()).toBe(false)
    expect(discountCell(wrapper).text()).toBe('-93%')
  })

  it('输入、输出比例不一致时显示「—」并说明原因', () => {
    const model = tokenModel()
    model.pricing!.output_price = 2e-5 // 官方 1.5e-5 → 比例 1.33,输入为 1
    const cell = discountCell(mountTable([model], 1))
    expect(cell.text()).toBe('—')
    expect(cell.find('[title]').attributes('title')).toBe('modelPlaza.table.discountInconsistent')
  })

  it('输入、输出比例相差在 1% 以内视为一致', () => {
    const model = tokenModel()
    model.pricing!.output_price = 1.5e-5 * 1.009
    expect(discountCell(mountTable([model], 1)).text()).toBe('-85%')
  })

  it('没有官方价时显示「—」', () => {
    const cell = discountCell(mountTable([tokenModel({ official_pricing: null })], 1))
    expect(cell.text()).toBe('—')
    expect(cell.find('[title]').attributes('title')).toBe('modelPlaza.table.discountNoBasis')
  })

  it('只有一侧(输入或输出)可比时用该侧比例', () => {
    const model = tokenModel()
    model.official_pricing!.output_price = null
    model.pricing!.output_price = 9e-5 // 不可比的一侧不参与
    expect(discountCell(mountTable([model], 1)).text()).toBe('-85%')
  })

  it('有阶梯时取最低档计算比例', () => {
    const model = tokenModel()
    model.pricing!.intervals = [
      { min_tokens: 200000, max_tokens: null, tier_label: '', input_price: 6e-6, output_price: 4.5e-5, cache_write_price: null, cache_read_price: null, per_request_price: null },
      { min_tokens: 0, max_tokens: 200000, tier_label: '', input_price: 3e-6, output_price: 1.5e-5, cache_write_price: null, cache_read_price: null, per_request_price: null }
    ]
    expect(discountCell(mountTable([model], 0.5)).text()).toBe('-93%')
  })

  it('按汇率换算:¥0.35 = $1、汇率 6.67 → -95%,悬停给出比例与汇率', () => {
    i18nState.interpolate = true
    try {
      const model = tokenModel()
      const wrapper = mountTable([model], 0.35, null, { fxRate: 6.67 })
      const cell = discountCell(wrapper)
      expect(cell.text()).toBe('-95%')
      const title = cell.find('[title]').attributes('title')!
      expect(title).toContain('modelPlaza.table.discountBasis')
      expect(title).toContain('"ratio":"¥0.35 = $1"')
      expect(title).toContain('"fx":"$1 = ¥6.67"')
    } finally {
      i18nState.interpolate = false
    }
  })

  it.each([
    { rate: 6.8, expected: 'modelPlaza.table.samePrice' },
    { rate: 6.79, expected: 'modelPlaza.table.samePrice' },
    { rate: 7.14, expected: '+5%' }
  ])('比官方贵或持平:倍率 $rate → $expected', ({ rate, expected }) => {
    expect(discountCell(mountTable([tokenModel()], rate)).text()).toBe(expected)
  })

  it('无效汇率回退为 6.8', () => {
    expect(discountCell(mountTable([tokenModel()], 1, null, { fxRate: 0 })).text()).toBe('-85%')
    expect(discountCell(mountTable([tokenModel()], 1, null, { fxRate: 7.25 })).text()).toBe('-86%')
  })

  it('分时时段行在专属倍率下同样划线公开折扣,两者都按时段价格计算', () => {
    const model = tokenModel({
      rate_multiplier: 1,
      user_rate_multiplier: 0.8,
      time_pricing: { timezone: 'Asia/Shanghai', periods: [{ start_time: '00:00', end_time: '08:00', multiplier: 0.5 }] }
    })
    const wrapper = mountTable([model], 1)
    const periodCell = discountCell(wrapper, 1)
    // 公开 1 × 0.5 → -93%;专属 0.8 × 0.5 → -94%
    expect(periodCell.get('[data-testid="plaza-discount-public"]').text()).toBe('-93%')
    expect(periodCell.findAll('span').at(-1)!.text()).toBe('-94%')
    expect(wrapper.findAll('tbody tr')[1].text()).toContain('¥1.20')
  })

  it('高峰倍率小于 1 时时段行披露为「下调」', () => {
    const model = tokenModel({
      time_pricing: { timezone: 'Asia/Shanghai', periods: [{ start_time: '00:00', end_time: '08:00', multiplier: 0.5 }] }
    })
    const wrapper = mountTable([model], 1, null, { peakWindow: '14:00-18:00', peakRateMultiplier: 0.8 })
    const title = wrapper.get('[title*="modelPlaza.table.timePricingRowHint"]').attributes('title')
    expect(title).toContain('modelPlaza.table.timePricingRowHintPeakDown')
  })
})

describe('PlazaModelPricingTable 官方峰闲参考价', () => {
  function flashModel(): PlazaModel {
    const model = tokenModel({ name: 'deepseek-v4.1-flash', platform: 'openai', rate_multiplier: 4.6 })
    Object.assign(model.pricing!, { input_price: 1.5e-7, output_price: 6e-7, cache_read_price: 3e-9, cache_write_price: null })
    model.official_pricing = {
      input_price: 1.5e-7, output_price: 6e-7, cache_read_price: 3e-9, cache_write_price: null,
      time_pricing: {
        timezone: 'Asia/Shanghai', weekdays_only: true,
        periods: [
          { start_time: '09:00', end_time: '12:00', multiplier: 2 },
          { start_time: '14:00', end_time: '18:00', multiplier: 2 }
        ]
      }
    }
    model.time_pricing = {
      timezone: 'Asia/Shanghai', weekdays_only: true,
      periods: model.official_pricing.time_pricing!.periods.map(p => ({ ...p, start_time: p.start_time + ':00', end_time: p.end_time + ':00' }))
    }
    return model
  }

  it('官方高峰输入/输出/缓存同时翻倍，两边同倍率时折扣不变，不乘本站倍率', () => {
    const model = flashModel()
    const original = JSON.stringify(model)
    const wrapper = mountTable([model], 4.6)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    const base = rows[0].findAll('td')
    expect(base[0].text()).toContain('modelPlaza.table.standardTimePrice')
    expect(base[1].text()).toContain('¥0.69')
    expect(base[4].text()).toBe('$0.15')
    expect(base[5].text()).toBe('$0.60')
    expect(base[6].text()).toContain('$0.003')
    for (const row of rows.slice(1)) {
      const cells = row.findAll('td')
      expect(cells[1].text()).toContain('¥1.38')
      expect(cells[4].text()).toBe('$0.30')
      expect(cells[5].text()).toBe('$1.20')
      expect(cells[6].text()).toContain('$0.006')
      expect(cells[7].text()).toBe(base[7].text())
    }
    expect(rows[1].text()).toContain('09:00–12:00')
    expect(rows[2].text()).toContain('14:00–18:00')
    expect(JSON.stringify(model)).toBe(original)
  })

  it('只配置官方分时时也展示官方峰价，本站固定价保持不变', () => {
    const model = flashModel()
    delete model.time_pricing
    const wrapper = mountTable([model], 4.6)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    const base = rows[0].findAll('td')
    const peak = rows[1].findAll('td')
    expect(peak[1].text()).toBe(base[1].text())
    expect(peak[4].text()).toBe('$0.30')
    expect(base[7].text()).toBe('-32%')
    expect(peak[7].text()).toBe('-66%')
  })

  it('官方与渠道窗口部分重叠时展示交集，不把渠道折扣套到官方', () => {
    const model = flashModel()
    model.time_pricing!.periods = [{ start_time: '10:00', end_time: '15:00', multiplier: 0.5 }]
    const rows = mountTable([model], 4.6).findAll('tbody tr')
    expect(rows).toHaveLength(6)
    const before = rows[1].findAll('td')
    expect(before[0].text()).toContain('09:00–10:00')
    expect(before[1].text()).toContain('¥0.69')
    expect(before[4].text()).toBe('$0.30')
    const gap = rows[3].findAll('td')
    expect(gap[0].text()).toContain('12:00–14:00')
    expect(gap[1].text()).toContain('¥0.345')
    expect(gap[4].text()).toBe('$0.15')
  })

  it('官方倍率同样用于专属用户的公开划线折扣和实际折扣', () => {
    const model = flashModel()
    model.user_rate_multiplier = 2.3
    const rows = mountTable([model], 4.6).findAll('tbody tr')
    const discounts = rows.map(row => row.get('[data-testid="plaza-discount"]').text())
    expect(discounts[1]).toBe(discounts[0])
    expect(discounts[2]).toBe(discounts[0])
    expect(rows[1].get('[data-testid="plaza-discount-public"]').text()).toBe('-32%')
  })

  it('跨时区不伪造同一时段比较，独立展示官方价格与原始时区', () => {
    const model = flashModel()
    model.time_pricing!.timezone = 'UTC'
    const wrapper = mountTable([model], 4.6)
    const row = wrapper.findAll('tbody tr')[1]
    expect(row.findAll('td')[4].text()).toContain('$0.15')
    expect(row.findAll('td')[4].text()).toContain('$0.30')
    expect(row.findAll('td')[4].text()).toContain('Asia/Shanghai')
    expect(row.get('[data-testid="plaza-discount"]').text()).toBe('—')
    expect(row.get('[data-testid="plaza-discount"] [title]').attributes('title')).toBe('modelPlaza.table.discountNoBasis')
  })
})
