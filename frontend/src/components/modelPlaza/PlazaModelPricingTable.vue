<template>
  <div class="plaza-pricing-table overflow-x-auto" :style="accentStyle">
    <table class="w-full min-w-[1000px] table-auto border-collapse text-sm tabular-nums">
      <colgroup>
        <col class="w-[25%]" />
        <col v-if="hasPaidContext" />
        <col class="w-[11%]" />
        <col class="w-[9%]" />
        <col class="w-[14%]" />
        <col v-if="hasOfficialContext" />
        <col class="w-[11%]" />
        <col class="w-[8%]" />
        <col class="w-[14%]" />
        <col class="w-[8%]" />
      </colgroup>
      <thead>
        <tr
          class="text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400"
        >
          <th
            rowspan="2"
            class="border-r border-gray-100 py-2.5 pl-5 pr-4 text-left align-middle dark:border-dark-700/60"
          >
            {{ t('modelPlaza.table.model') }}
          </th>
          <th :colspan="hasPaidContext ? 4 : 3" class="pz-bg pt-2 text-center">
            <div class="pz-title border-b pb-2 font-semibold">
              {{ t('modelPlaza.table.paidPrice') }}
              <span class="pz-unit ml-1 normal-case font-normal">{{ t('modelPlaza.table.paidUnitPerMillion', { symbol: BALANCE_SYMBOL }) }}</span>
            </div>
          </th>
          <th
            :colspan="hasOfficialContext ? 4 : 3"
            class="border-l border-gray-100 pt-2 text-center dark:border-dark-700/60"
          >
            <div class="border-b border-gray-200 pb-2 text-gray-400 dark:border-dark-600 dark:text-dark-500">
              {{ t('modelPlaza.table.officialPrice') }}
              <span class="ml-1 normal-case font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.officialUnitPerMillion', { symbol: OFFICIAL_SYMBOL }) }}</span>
            </div>
          </th>
          <th
            rowspan="2"
            class="whitespace-pre-line border-l border-gray-100 py-2.5 pl-3 pr-5 text-right align-middle leading-tight dark:border-dark-700/60"
          >
            <!-- CUSTOM: 「相比官方价」折扣列(原「价格比例」);文案内的换行分成「相比 / 官方价」两行,不撑宽列 -->
            {{ t('modelPlaza.table.vsOfficial') }}
          </th>
        </tr>
        <tr
          class="border-b border-gray-200 text-left text-[11px] font-medium uppercase leading-4 tracking-wide text-gray-400 dark:border-dark-700 dark:text-dark-500"
        >
          <th v-if="hasPaidContext" class="pz-context pz-bg" aria-hidden="true"></th>
          <th scope="col" class="pz-bg px-3 py-2 text-left font-medium">{{ t('modelPlaza.table.input') }}</th>
          <th class="pz-bg px-3 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
          <th class="pz-bg px-3 py-2 font-medium">{{ t('modelPlaza.table.cache') }}</th>
          <th v-if="hasOfficialContext" class="pz-context border-l border-gray-100 dark:border-dark-700/60" aria-hidden="true"></th>
          <th scope="col" class="px-3 py-2 text-left font-medium" :class="{ 'border-l border-gray-100 dark:border-dark-700/60': !hasOfficialContext }">
            {{ t('modelPlaza.table.input') }}
          </th>
          <th class="px-3 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
          <th class="px-3 py-2 font-medium">{{ t('modelPlaza.table.cache') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="{ model: m, period, schedule, weekendsOnly, key, rate, discount, referencePrices } in rows"
          :key="key"
          class="border-b border-gray-100 transition-colors last:border-b-0 hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/50"
        >
          <!-- 模型名 + 非 token 计费模式徽章;分时时段行额外标注时段 -->
          <td class="border-r border-gray-100 py-2.5 pl-5 pr-4 align-middle dark:border-dark-700/60">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="inline-flex min-w-0 items-center gap-1">
                <span class="min-w-0 break-words font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                <button
                  type="button"
                  class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-primary-400"
                  :title="t('modelPlaza.table.copyModelId', { model: m.name })"
                  :aria-label="t('modelPlaza.table.copyModelId', { model: m.name })"
                  @click="copyToClipboard(m.name)"
                >
                  <Icon name="copy" size="sm" aria-hidden="true" />
                </button>
              </span>
              <!-- 时段徽章紧跟模型名,其余徽章排在后面,空间不足时先换行的是它们 -->
              <span
                v-if="period"
                class="inline-flex items-center whitespace-nowrap rounded-md bg-gray-100 px-1 py-0.5 font-mono text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="timePricingRowHint(schedule, weekendsOnly)"
              >
                <span v-if="schedule?.weekdays_only" class="mr-1 font-sans">{{
                  t('modelPlaza.table.timePricingWeekdays')
                }}</span>
                <span v-if="weekendsOnly" class="mr-1 font-sans">{{ t('modelPlaza.table.timePricingWeekends') }}</span>
                {{ formatTimeWindow(period) }}
              </span>
              <span v-if="!period && m.official_pricing?.time_pricing" class="text-[10px] text-gray-500 dark:text-dark-400">
                {{ t('modelPlaza.table.standardTimePrice') }}
              </span>
              <span
                v-if="platform && m.platform !== platform"
                :class="[
                  'inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                  platformBadgeLightClass(m.platform)
                ]"
              >
                {{ platformLabel(m.platform) }}
              </span>
              <span
                v-if="billingMode(m) !== BILLING_MODE_TOKEN"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
              >
                {{ billingModeLabel(m) }}
              </span>
              <span
                v-if="m.long_context_basis === 'marginal'"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="t('modelPlaza.table.tierHintMarginal')"
              >
                {{ t('modelPlaza.table.marginalBadge') }}
              </span>
              <span
                v-for="([effort, multiplier]) in reasoningEffortMultipliers(m)"
                :key="effort"
                class="rounded-md bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
                :title="t('modelPlaza.table.reasoningMultiplierHint', { effort, multiplier })"
                :data-reasoning-effort="effort"
              >
                {{ t('modelPlaza.table.reasoningMultiplierBadge', { effort, multiplier }) }}
              </span>
            </div>
          </td>

          <!-- token 计费:输入 / 输出 / 缓存(写/读),有阶梯时每档一行;档位标签独立成列,价格列按行对齐 -->
          <template v-if="billingMode(m) === BILLING_MODE_TOKEN">
            <td v-if="hasPaidContext" class="pz-context pz-cell py-2.5 pl-3 align-middle">
              <div v-for="(iv, idx) in tokenIntervals(m)" :key="idx" class="whitespace-nowrap text-xs leading-5">
                <span class="font-sans text-gray-400 dark:text-dark-500" :title="tierHint(m)">{{ tierLabel(iv) }}</span>
              </div>
            </td>
            <td class="pz-cell px-3 py-2.5 text-left align-middle font-mono font-semibold text-gray-900 dark:text-gray-50">
              <template v-if="tokenIntervals(m).length">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5"
                >
                  <span>{{ paidPerMillion(iv.input_price, rate) }}</span>
                </div>
              </template>
              <template v-else>{{ paidPerMillion(m.pricing?.input_price, rate) }}</template>
            </td>
            <td class="pz-cell px-3 py-2.5 align-middle font-mono font-semibold text-gray-900 dark:text-gray-50">
              <template v-if="tokenIntervals(m).length">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5"
                  :title="tierHint(m)"
                >
                  {{ paidPerMillion(iv.output_price, rate) }}
                </div>
              </template>
              <template v-else>{{ paidPerMillion(m.pricing?.output_price, rate) }}</template>
            </td>
            <td class="pz-cell px-3 py-2.5 align-middle">
              <template v-if="hasTierCachePricing(tokenIntervals(m))">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200"
                  :title="tierHint(m)"
                >
                  <template v-if="iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null">
                    <span class="font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWriteShort') }}</span>
                    {{ paidPerMillion(iv.cache_write_price, rate) }}
                    <template v-if="iv.cache_write_1h_price != null"
                      ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (1h </span>{{ paidPerMillion(iv.cache_write_1h_price, rate)
                      }}<span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                    ><template v-if="iv.cache_write_12h_price != null"
                      ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (12h </span>{{ paidPerMillion(iv.cache_write_12h_price, rate)
                      }}<span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                    >
                    <span class="ml-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheReadShort') }}</span>
                    {{ paidPerMillion(iv.cache_read_price, rate) }}
                  </template>
                  <span v-else class="text-gray-400 dark:text-dark-500">-</span>
                </div>
              </template>
              <div
                v-else-if="hasCachePricing(m)"
                class="space-y-0.5 font-mono text-xs text-gray-800 dark:text-gray-200"
              >
                <div>
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWrite') }}</span>
                  {{ paidPerMillion(m.pricing?.cache_write_price, rate)
                  }}<template v-if="m.pricing?.cache_write_1h_price != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (1h </span>{{ paidPerMillion(m.pricing.cache_write_1h_price, rate)
                    }}<span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                  ><template v-if="m.pricing?.cache_write_12h_price != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (12h </span>{{ paidPerMillion(m.pricing.cache_write_12h_price, rate)
                    }}<span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                  >
                </div>
                <div>
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheRead') }}</span>
                  {{ paidPerMillion(m.pricing?.cache_read_price, rate) }}
                </div>
              </div>
              <span v-else class="text-gray-400 dark:text-dark-500">-</span>
            </td>
          </template>

          <!-- 按次 / 按图片计费:实付区整体合并,阶梯芯片或单一按次价 -->
          <template v-else>
            <td :colspan="hasPaidContext ? 4 : 3" class="pz-cell px-3 py-2.5 align-middle">
              <div
                v-if="videoTables.get(m)"
                class="inline-grid items-center gap-x-3 gap-y-1 text-xs"
                :style="{ gridTemplateColumns: `auto repeat(${videoTables.get(m)!.resolutions.length}, auto)` }"
                data-test="plaza-video-tiers"
              >
                <span class="text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
                <span
                  v-for="resolution in videoTables.get(m)!.resolutions"
                  :key="resolution"
                  class="text-right text-gray-400 dark:text-dark-500"
                >{{ resolution }}</span>
                <template v-for="row in videoTables.get(m)!.rows" :key="row.key">
                  <span class="text-gray-500 dark:text-dark-400">{{ row.label }}</span>
                  <span
                    v-for="(price, idx) in row.prices"
                    :key="idx"
                    class="text-right font-mono text-gray-800 dark:text-gray-200"
                    :data-test="`plaza-video-${row.key}-price`"
                  >{{ price }}</span>
                </template>
              </div>
              <div
                v-else-if="requestIntervals(m).length"
                class="flex flex-wrap items-center gap-1.5"
              >
                <span
                  v-for="(iv, idx) in requestIntervals(m)"
                  :key="idx"
                  class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-800 dark:bg-dark-700/60 dark:text-gray-200"
                >
                  <span class="font-sans text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</span>
                  {{ paidRequestPrice(m, iv.per_request_price)
                  }}<span class="font-sans text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
                </span>
              </div>
              <template v-else-if="m.pricing?.per_request_price != null">
                <span class="font-mono font-semibold text-gray-900 dark:text-gray-50">
                  {{ paidRequestPrice(m, m.pricing.per_request_price) }}
                </span>
                <span class="ml-1 text-xs text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
              </template>
              <span v-else class="text-gray-400 dark:text-dark-500">-</span>
            </td>
          </template>

          <!-- 官方参考价只乘官方分时因子，不能使用本站/渠道倍率。 -->
          <td v-if="hasOfficialContext" class="pz-context border-l border-gray-100 py-2.5 pl-3 align-middle dark:border-dark-700/60">
            <div v-for="(iv, idx) in officialIntervals(m)" :key="idx" class="whitespace-nowrap text-xs leading-5">
              <span class="font-sans text-gray-400 dark:text-dark-500" :title="t('modelPlaza.table.tierHint')">{{ tierLabel(iv) }}</span>
            </div>
          </td>
          <td
            class="px-3 py-2.5 text-left align-middle font-mono text-xs text-gray-500 dark:text-dark-400"
            :class="{ 'border-l border-gray-100 dark:border-dark-700/60': !hasOfficialContext }"
          >
            <div v-for="(reference, referenceIndex) in referencePrices" :key="referenceIndex">
              <div v-if="reference.label" class="font-sans text-[10px] text-gray-400 dark:text-dark-500">{{ reference.label }}</div>
              <template v-if="officialIntervals(m).length">
                <div
                  v-for="(iv, idx) in officialIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap leading-5"
                >
                  <span>{{ official(iv.input_price, reference.multiplier) }}</span>
                </div>
              </template>
              <template v-else>{{ official(m.official_pricing?.input_price, reference.multiplier) }}</template>
            </div>
          </td>
          <td class="px-3 py-2.5 align-middle font-mono text-xs text-gray-500 dark:text-dark-400">
            <div v-for="(reference, referenceIndex) in referencePrices" :key="referenceIndex">
              <div v-if="reference.label" class="font-sans text-[10px] text-gray-400 dark:text-dark-500">{{ reference.label }}</div>
              <template v-if="officialIntervals(m).length">
                <div
                  v-for="(iv, idx) in officialIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap leading-5"
                  :title="t('modelPlaza.table.tierHint')"
                >
                  {{ official(iv.output_price, reference.multiplier) }}
                </div>
              </template>
              <template v-else>{{ official(m.official_pricing?.output_price, reference.multiplier) }}</template>
            </div>
          </td>
          <td class="px-3 py-2.5 align-middle">
            <div v-for="(reference, referenceIndex) in referencePrices" :key="referenceIndex">
              <div v-if="reference.label" class="font-sans text-[10px] text-gray-400 dark:text-dark-500">{{ reference.label }}</div>
              <template v-if="hasTierCachePricing(officialIntervals(m))">
                <div
                  v-for="(iv, idx) in officialIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-500 dark:text-dark-400"
                  :title="t('modelPlaza.table.tierHint')"
                >
                  <template v-if="iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null">
                    <span class="font-sans text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWriteShort') }}</span>
                    {{ official(iv.cache_write_price, reference.multiplier) }}
                    <template v-if="iv.cache_write_1h_price != null"
                      ><span class="font-sans text-gray-400 dark:text-dark-500"> (1h </span>{{ official(iv.cache_write_1h_price, reference.multiplier)
                      }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                    ><template v-if="iv.cache_write_12h_price != null"
                      ><span class="font-sans text-gray-400 dark:text-dark-500"> (12h </span>{{ official(iv.cache_write_12h_price, reference.multiplier)
                      }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                    >
                    <span class="ml-1 font-sans text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheReadShort') }}</span>
                    {{ official(iv.cache_read_price, reference.multiplier) }}
                  </template>
                  <span v-else class="text-gray-400 dark:text-dark-500">-</span>
                </div>
              </template>
              <div
                v-else-if="m.official_pricing && hasOfficialCache(m.official_pricing)"
                class="space-y-0.5 font-mono text-xs text-gray-500 dark:text-dark-400"
              >
                <div>
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWrite') }}</span>
                  {{ official(m.official_pricing.cache_write_price, reference.multiplier)
                  }}<template v-if="m.official_pricing.cache_write_1h_price != null"
                    ><span class="font-sans text-gray-400 dark:text-dark-500"> (1h </span>{{ official(m.official_pricing.cache_write_1h_price, reference.multiplier)
                    }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                  ><template v-if="m.official_pricing.cache_write_12h_price != null"
                    ><span class="font-sans text-gray-400 dark:text-dark-500"> (12h </span>{{ official(m.official_pricing.cache_write_12h_price, reference.multiplier)
                    }}<span class="font-sans text-gray-400 dark:text-dark-500">)</span></template
                  >
                </div>
                <div>
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheRead') }}</span>
                  {{ official(m.official_pricing.cache_read_price, reference.multiplier) }}
                </div>
              </div>
              <span v-else class="text-gray-400 dark:text-dark-500">-</span>
            </div>
          </td>

          <!-- CUSTOM: 相比官方价的折扣(本站 ¥ ÷ 官方 $ ÷ 汇率);专属倍率生效的行划线展示公开折扣
               (上下排列,不撑宽列);分时时段行按时段价格计算;换算依据放悬停提示 -->
          <td
            class="whitespace-nowrap border-l border-gray-100 py-2.5 pl-3 pr-5 text-right align-middle font-mono text-xs dark:border-dark-700/60"
            data-testid="plaza-discount"
          >
            <span
              v-if="discount.publicText"
              class="block text-[11px] leading-tight text-gray-400 line-through dark:text-dark-500"
              :title="discount.publicTitle"
              data-testid="plaza-discount-public"
              >{{ discount.publicText }}</span
            >
            <span :class="[discount.publicText ? 'block' : '', discountToneClass(discount.tone)]" :title="discount.title">{{
              discount.text
            }}</span>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { VIDEO_PRICE_DECIMALS, formatScaled, resolveIntervalPrices } from '@/utils/pricing'
import { BALANCE_SYMBOL, OFFICIAL_SYMBOL, effectiveRate as resolveEffectiveRate, formatRateRatio } from '@/utils/balanceCurrency'
import {
  discountTone,
  formatDiscount,
  formatFxRate,
  peakAdjustment,
  priceDiscount,
  ratiosAgree,
  resolveUsdCnyRate,
  type DiscountTone
} from '@/utils/priceDiscount'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { platformAccentColor, platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_IMAGE,
  BILLING_MODE_VIDEO,
  REASONING_EFFORT_LEVELS,
  type BillingMode
} from '@/constants/channel'
import type { PlazaModel, PlazaTimePricing, PlazaTimePricingPeriod } from '@/api/modelPlaza'
import { plazaPriceTimeRows } from '@/utils/modelPlazaTimePricing'
import type { UserPricingInterval } from '@/api/channels'
import { videoPriceTiers } from '@/utils/videoPricingTiers'

function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap(effort => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

const props = defineProps<{
  models: PlazaModel[]
  /** 分组平台;实付分区底色随平台着色,未知平台回退品牌青。 */
  platform?: string
  /** 分组默认倍率(旧后端模型行缺少 rate_multiplier 时的回退)。 */
  rateMultiplier: number
  /** 用户在该分组的专属倍率(旧后端回退用;新后端按模型行的 user_rate_multiplier)。 */
  userRateMultiplier?: number | null
  /** 生图独立倍率:true 时图片计费模型的实付倍率取 imageRateMultiplier,不取分组/专属倍率。 */
  imageRateIndependent?: boolean
  imageRateMultiplier?: number | null
  /** 视频独立倍率开启时，覆盖分组/用户专属倍率，与后端视频计费保持一致。 */
  videoRateIndependent?: boolean
  videoRateMultiplier?: number | null
  /**
   * 高峰窗口描述(含倍率与服务器时区标注),空串/缺省 = 分组未启用高峰。
   * 表格所有价格均为不含高峰因子的口径,该窗口仅用于分时时段行的 tooltip 披露:
   * 与高峰重叠的部分实付还会再乘高峰倍率。
   */
  peakWindow?: string
  peakRateMultiplier?: number | null
  /** CUSTOM: 美元汇率(1 USD = x CNY),只用于折扣列;缺省或无效按 6.8。 */
  fxRate?: number | null
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()

// 上下文标签独立成列，由原生表格统一列宽；表头及所有输入价格保持左对齐。
const hasPaidContext = computed(() => props.models.some(m => billingMode(m) === BILLING_MODE_TOKEN && tokenIntervals(m).length > 0))
const hasOfficialContext = computed(() => props.models.some(m => officialIntervals(m).length > 0))

/** 实付分区只从平台拿一个主色,浅底/标题/下划线全部由 scoped CSS 用 color-mix 派生。 */
const accentStyle = computed(() => ({ '--plaza-accent': platformAccentColor(props.platform ?? '') }))

const PER_MILLION = 1_000_000

/**
 * 展示顺序:
 * 1. token 计费的排在前,按图/按次计费的沉到末尾——它们的官方 token 价与实付的按张/按次价不同量纲,混排无意义;
 * 2. 组内按官方输出价从高到低,无官方价的排最后;
 * 3. 同价按名称降序(新版本号在前,如 gpt-5.6 先于 gpt-5.5)。
 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    const pa = a.official_pricing?.output_price ?? null
    const pb = b.official_pricing?.output_price ?? null
    if (pa != null && pb != null && pa !== pb) return pb - pa
    if (pa != null && pb == null) return -1
    if (pa == null && pb != null) return 1
    return b.name.localeCompare(a.name)
  })
})

/** 分组生效倍率 = 专属 ?? 分组;仅用于旧后端(模型行无倍率字段)回退。 */
const groupEffectiveRate = computed(() => resolveEffectiveRate(props.rateMultiplier, props.userRateMultiplier) ?? props.rateMultiplier)

/**
 * CUSTOM: 每行生效倍率 = 模型行专属 ?? 模型行公开(模型单独倍率 ?? 分组倍率) ?? 分组生效倍率(旧后端)。
 * 后端只在该模型没有单独倍率时才给出专属倍率。
 */
function rowRate(m: PlazaModel): number {
  return m.user_rate_multiplier ?? m.rate_multiplier ?? groupEffectiveRate.value
}

/** CUSTOM: 每行公开倍率(不含用户专属),用于专属行划线展示的公开折扣。 */
function publicRate(m: PlazaModel): number {
  return m.rate_multiplier ?? props.rateMultiplier
}

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
}

function billingModeLabel(m: PlazaModel): string {
  switch (billingMode(m)) {
    case BILLING_MODE_IMAGE: return t('modelPlaza.table.perImage')
    case BILLING_MODE_VIDEO: return t('modelPlaza.table.perSecond')
    default: return t('modelPlaza.table.perRequest')
  }
}

/** 价格统一保底 2 位小数,更长的有效小数原样保留。 */
const MIN_DECIMALS = 2

/** 表格行:每个模型一行标准价;配置了分时倍率的模型再按时段各加一行。 */
interface PlazaRow {
  model: PlazaModel
  period: PlazaTimePricingPeriod | null
  schedule?: PlazaTimePricing
  weekendsOnly?: boolean
  referencePrices: Array<{ multiplier: number; label?: string }>
  key: string
  /** CUSTOM: 本行实付倍率 = 该模型生效倍率(时段行再乘时段倍率)。 */
  rate: number
  /** CUSTOM: 本行「相比官方价」单元格。 */
  discount: DiscountCell
}

const rows = computed<PlazaRow[]>(() =>
  sortedModels.value.flatMap((m) =>
    plazaPriceTimeRows(m.time_pricing, m.official_pricing?.time_pricing).map<PlazaRow>((row, idx) => ({
      model: m,
      period: row.period,
      schedule: row.schedule,
      weekendsOnly: row.weekendsOnly,
      key: `${m.platform}:${m.name}:${idx}`,
      rate: periodRate(rowRate(m), row.period),
      discount: discountCell(m, row.period, row.officialMultiplier),
      referencePrices: officialReferences(m, row.officialMultiplier)
    }))
  )
)

/** 跨时区规则无法作为同一时段比较；独立列出官方时刻表，而不是猜测换算。 */
function officialReferences(m: PlazaModel, multiplier: number | null): PlazaRow['referencePrices'] {
  if (multiplier != null) return [{ multiplier }]
  const schedule = m.official_pricing?.time_pricing
  return [
    { multiplier: 1, label: t('modelPlaza.table.standardTimePrice') },
    ...(schedule?.periods ?? []).map(period => ({
      multiplier: period.multiplier,
      label: `${schedule?.weekdays_only ? t('modelPlaza.table.timePricingWeekdays') + ' ' : ''}${formatTimeWindow(period)} (${schedule?.timezone})`
    }))
  ]
}

/** 时段行的倍率 = 基础倍率 × 时段倍率(去掉浮点噪声);标准行原样返回。 */
function periodRate(rate: number, period: PlazaTimePricingPeriod | null): number {
  if (!period) return rate
  return Math.round(rate * period.multiplier * 1000) / 1000
}

/** 实付价(本站价) = 渠道单价 × 本行倍率,按 ¥/1M token 展示(CUSTOM: 余额单位、按模型倍率)。 */
function paidPerMillion(value: number | null | undefined, rate: number): string {
  if (value == null) return '-'
  return formatScaled(value * rate, PER_MILLION, MIN_DECIMALS, BALANCE_SYMBOL)
}

/** 非 token 行的生效倍率，图片和视频可分别覆盖通用倍率(CUSTOM: 通用倍率按模型行)。 */
function requestRate(m: PlazaModel): number {
  if (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true) {
    return Math.max(0, props.videoRateMultiplier ?? 1)
  }
  return billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true
    ? (props.imageRateMultiplier ?? 1)
    : rowRate(m)
}

/** 非 token 单价乘该行生效倍率，不换算为每百万 token；视频每秒单价最多 4 位小数。 */
function paidRequestPrice(m: PlazaModel, value: number | null | undefined): string {
  if (value == null) return '-'
  const maxDecimals = billingMode(m) === BILLING_MODE_VIDEO ? VIDEO_PRICE_DECIMALS : undefined
  return formatScaled(value * requestRate(m), 1, MIN_DECIMALS, BALANCE_SYMBOL, maxDecimals)
}

/** 官方参考价只乘官方时段因子，保持 $。 */
function official(value: number | null | undefined, multiplier: number): string {
  if (value == null) return '-'
  return formatScaled(value * multiplier, PER_MILLION, MIN_DECIMALS, OFFICIAL_SYMBOL)
}

// ==================== CUSTOM: 相比官方价 ====================

interface DiscountCell {
  text: string
  tone: DiscountTone
  title: string
  /** 专属倍率生效时划线展示的公开折扣。 */
  publicText?: string
  publicTitle?: string
}

type BaseRatio = { ok: true; ratio: number } | { ok: false; reason: 'noBasis' | 'inconsistent' }

const fx = computed(() => resolveUsdCnyRate(props.fxRate))

/**
 * 倍率为 1 时「本站价 ÷ 官方价」的比例(美元口径)。取首档(有阶梯时取最低档)的输入、输出价:
 * 两者都有时相对差 ≤ 1% 才算一致(取平均),只有其一时用其一;都没有、没有官方价或非 token 计费 → 无法折算。
 */
function baseRatio(m: PlazaModel): BaseRatio {
  if (billingMode(m) !== BILLING_MODE_TOKEN || !m.pricing) return { ok: false, reason: 'noBasis' }
  const paid = tokenIntervals(m)[0] ?? m.pricing
  const official = officialIntervals(m)[0] ?? m.official_pricing
  if (!official) return { ok: false, reason: 'noBasis' }
  const ratios = ([
    [paid.input_price, official.input_price],
    [paid.output_price, official.output_price]
  ] as const).flatMap(([p, o]) => (p != null && o != null && o > 0 ? [p / o] : []))
  if (ratios.length === 0) return { ok: false, reason: 'noBasis' }
  if (ratios.length === 2 && !ratiosAgree(ratios[0], ratios[1])) return { ok: false, reason: 'inconsistent' }
  return { ok: true, ratio: ratios.reduce((sum, r) => sum + r, 0) / ratios.length }
}

function discountText(ratio: number): { text: string; tone: DiscountTone; title: string } {
  const d = priceDiscount(ratio, fx.value)
  return {
    text: formatDiscount(d, t('modelPlaza.table.samePrice')),
    tone: discountTone(d),
    title: t('modelPlaza.table.discountBasis', { ratio: formatRateRatio(ratio), fx: formatFxRate(fx.value) })
  }
}

function discountCell(m: PlazaModel, period: PlazaTimePricingPeriod | null, officialMultiplier: number | null): DiscountCell {
  if (officialMultiplier == null) {
    return { text: formatDiscount(null, ''), tone: 'none', title: t('modelPlaza.table.discountNoBasis') }
  }
  const base = baseRatio(m)
  if (!base.ok) {
    return {
      text: formatDiscount(null, ''),
      tone: 'none',
      title: t(base.reason === 'inconsistent' ? 'modelPlaza.table.discountInconsistent' : 'modelPlaza.table.discountNoBasis')
    }
  }
  const rate = periodRate(rowRate(m), period)
  const cell: DiscountCell = discountText(base.ratio * rate / officialMultiplier)
  const pubRate = periodRate(publicRate(m), period)
  if (pubRate !== rate) {
    const pub = discountText(base.ratio * pubRate / officialMultiplier)
    cell.publicText = pub.text
    cell.publicTitle = t('modelPlaza.table.publicDiscountHint', { basis: pub.title })
  }
  return cell
}

function discountToneClass(tone: DiscountTone): string {
  switch (tone) {
    case 'cheaper':
      return 'font-bold text-emerald-600 dark:text-emerald-400'
    case 'pricier':
      return 'font-bold text-amber-600 dark:text-amber-400'
    case 'same':
      return 'font-sans font-semibold text-gray-600 dark:text-gray-300'
    default:
      return 'text-gray-400 dark:text-dark-500'
  }
}

/** 非 token 计费的单位后缀:按图片 → “/ 张”,视频按秒 → “/ 秒”,按次 → “/ 次”。 */
function perUnitSuffix(m: PlazaModel): string {
  switch (billingMode(m)) {
    case BILLING_MODE_IMAGE: return t('modelPlaza.table.perUnitImage')
    case BILLING_MODE_VIDEO: return t('modelPlaza.table.perUnitSecond')
    default: return t('modelPlaza.table.perUnitRequest')
  }
}

function hasCachePricing(m: PlazaModel): boolean {
  return m.pricing?.cache_write_price != null || m.pricing?.cache_write_1h_price != null || m.pricing?.cache_write_12h_price != null || m.pricing?.cache_read_price != null
}

function hasOfficialCache(o: NonNullable<PlazaModel['official_pricing']>): boolean {
  return o.cache_write_price != null || o.cache_read_price != null || o.cache_write_1h_price != null || o.cache_write_12h_price != null
}

/**
 * 时段行 tooltip:仅工作日生效的配置换用带周末回落说明的文案;
 * 分组启用高峰倍率时追加披露——本行价格不含高峰因子,与高峰窗口重叠的部分实付再乘高峰倍率。
 */
function timePricingRowHint(schedule?: PlazaTimePricing, weekendsOnly = false): string {
  const key = weekendsOnly
    ? 'modelPlaza.table.timePricingRowHintWeekends'
    : schedule?.weekdays_only
      ? 'modelPlaza.table.timePricingRowHintWeekdays'
      : 'modelPlaza.table.timePricingRowHint'
  let hint = t(key, { timezone: schedule?.timezone })
  // CUSTOM: 高峰披露改为「价格上浮 / 下调 x%」,不出现倍率数字
  const peak = peakAdjustment(props.peakRateMultiplier)
  if (props.peakWindow && peak.direction !== 'none') {
    hint += t(
      peak.direction === 'up' ? 'modelPlaza.table.timePricingRowHintPeakUp' : 'modelPlaza.table.timePricingRowHintPeakDown',
      { window: props.peakWindow, percent: peak.percent }
    )
  }
  return hint
}

/** “00:30–08:30”;整分钟的 HH:mm:ss 省略秒。 */
function formatTimeWindow(p: PlazaTimePricingPeriod): string {
  const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, '$1')
  return `${clock(p.start_time)}–${clock(p.end_time)}`
}

/** 上下文档位按下限升序展示(后端已升序,此处兜底)。 */
function sortByContext(intervals: UserPricingInterval[]): UserPricingInterval[] {
  return [...intervals].sort((a, b) => a.min_tokens - b.min_tokens)
}

/** token 模式的阶梯定价(内联进输入/输出/缓存列)。 */
function tokenIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext(m.pricing?.intervals ?? []).map(iv => resolveIntervalPrices(iv, m.pricing!))
}

/** 官方阶梯(后端按目录规则合成,不受分组开关影响)。 */
function officialIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext(m.official_pricing?.intervals ?? [])
}

/** 任一档带缓存价才按档渲染缓存列;否则沿用平价的写入/读取两行。 */
function hasTierCachePricing(intervals: UserPricingInterval[]): boolean {
  return intervals.some((iv) =>
    iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null || iv.cache_read_price != null ||
    iv.cache_write_multiplier != null || iv.cache_read_multiplier != null
  )
}

/** 档位说明:整单按档计价,或(平台旧规则)仅超出部分按档计价。 */
function tierHint(m: PlazaModel): string {
  return m.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
}


const videoTables = computed(() => new Map(props.models.map((m) => [m, videoTierTable(m)])))

/**
 * 视频分档表:列为各分辨率,行为普通 / 带参考视频的每秒单价(未配置为 -);没有分档时为 null,按单一价格展示。
 */
function videoTierTable(m: PlazaModel): { resolutions: string[], rows: Array<{ key: string, label: string, prices: string[] }> } | null {
  if (billingMode(m) !== BILLING_MODE_VIDEO) return null
  const tiers = videoPriceTiers(m.pricing)
  if (tiers.length === 0) return null
  const rows = [{ key: 'plain', label: t('modelPlaza.table.plainVideo'), prices: tiers.map((tier) => paidRequestPrice(m, tier.price)) }]
  if (tiers.some((tier) => tier.refPrice != null)) {
    rows.push({ key: 'ref', label: t('modelPlaza.table.withRefVideo'), prices: tiers.map((tier) => paidRequestPrice(m, tier.refPrice)) })
  }
  return { resolutions: tiers.map((tier) => tier.resolution), rows }
}

/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
function requestIntervals(m: PlazaModel): UserPricingInterval[] {
  return (m.pricing?.intervals ?? []).filter((iv) => iv.per_request_price != null)
}

/**
 * 档位标签:优先后端/管理员给出的 tier_label,否则按区间生成统一形态——
 * 有上限为「≤上限」,末档为「>下限」;档位升序排列,相邻的 ≤100K / ≤200K 即表示 (100K,200K]。
 */
function tierLabel(iv: UserPricingInterval): string {
  if (iv.tier_label) return iv.tier_label
  const { min_tokens: min, max_tokens: max } = iv
  return max == null ? `>${formatTokenCount(min)}` : `≤${formatTokenCount(max)}`
}

function formatTokenCount(n: number): string {
  if (n >= 1_000_000) return `${trimZero(n / 1_000_000)}M`
  if (n >= 1_000) return `${trimZero(n / 1_000)}K`
  return String(n)
}

function trimZero(n: number): string {
  return String(Math.round(n * 100) / 100)
}
</script>

<style scoped>
/* 实付分区配色统一从 --plaza-accent(平台主色)派生,新增平台无需扩展样式 */
.plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 88%, black);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 7%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 13%, transparent);
}

.dark .plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 70%, white);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 6%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 10%, transparent);
}

.pz-bg,
.pz-cell {
  background-color: var(--pz-bg);
}

.pz-cell {
  transition: background-color 150ms cubic-bezier(0.4, 0, 0.2, 1);
}

tbody tr:hover .pz-cell {
  background-color: var(--pz-bg-hover);
}

.pz-title {
  /* color-mix 不可用的老浏览器回退为平台原色 */
  color: var(--plaza-accent);
  color: var(--pz-title);
  border-color: color-mix(in srgb, var(--pz-title) 30%, transparent);
}

.pz-unit {
  color: color-mix(in srgb, var(--pz-title) 62%, transparent);
}
</style>
