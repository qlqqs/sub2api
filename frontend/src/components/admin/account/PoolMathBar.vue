<template>
  <button class="flex w-full min-w-24 items-center gap-2 rounded py-1 text-xs focus-visible:ring-2 focus-visible:ring-primary-500"
    :aria-label="t('admin.pool.viewCheck', { name, result: t('admin.pool.states.' + state) })"
    :title="t('admin.pool.timelineHint', { count: segmentCount, minutes: pollMinutes })" @click.stop="emit('open')">
    <span class="flex min-w-0 flex-1 gap-px" aria-hidden="true">
      <span v-for="segment in segments" :key="segment.start" class="h-1.5 min-w-0 flex-1 rounded-sm"
        :class="colors[segment.status]" :data-status="segment.status"
        :title="formatDateTimeToMinute(new Date(segment.start)) + ' · ' + t('admin.pool.states.' + segment.status)" />
    </span>
    <span class="whitespace-nowrap" :class="state === 'normal' ? 'text-emerald-600 dark:text-emerald-400' : state === 'degraded' ? 'text-red-600 dark:text-red-400' : 'text-gray-500'">
      {{ t('admin.pool.states.' + state) }} ›
    </span>
  </button>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MathCheckSummary } from '@/api/admin/poolSettings'
import { formatDateTimeToMinute } from '@/utils/format'

const props = defineProps<{ name: string; records?: MathCheckSummary[]; error?: boolean; now: number; pollMinutes: number }>()
const emit = defineEmits<{ open: [] }>()
const { t } = useI18n()
const segmentCount = 24
const colors = {
  normal: 'bg-emerald-500', degraded: 'bg-red-500', inconclusive: 'bg-amber-400',
  empty: 'bg-gray-100 dark:bg-dark-700'
}
const segments = computed(() => {
  const minutes = Number.isInteger(props.pollMinutes) && props.pollMinutes >= 1 ? props.pollMinutes : 5
  const duration = minutes * 60000
  const latestStart = Math.floor(props.now / duration) * duration
  const firstStart = latestStart - (segmentCount - 1) * duration
  const slots = Array.from({ length: segmentCount }, (_, i) => ({
    start: firstStart + i * duration,
    status: 'empty' as keyof typeof colors,
    checkedAt: -Infinity
  }))
  for (const check of props.records ?? []) {
    const checkedAt = Date.parse(check.checked_at)
    if (!Number.isFinite(checkedAt) || checkedAt > props.now) continue
    const index = Math.floor((checkedAt - firstStart) / duration)
    const slot = slots[index]
    if (!slot || checkedAt <= slot.checkedAt) continue
    if (check.status !== 'normal' && check.status !== 'degraded' && check.status !== 'inconclusive') continue
    slot.status = check.status
    slot.checkedAt = checkedAt
  }
  return slots
})
const state = computed(() => {
  if (props.error) return 'unavailable'
  if (!props.records) return 'loading'
  return segments.value[segmentCount - 1]!.status
})
</script>
