<template>
  <!-- Shared from the existing account data import dialog. -->
  <div>
    <label v-if="label" class="input-label">{{ label }}</label>
    <div
      class="flex items-center justify-between gap-3 rounded-lg border border-dashed px-4 py-3 transition-colors"
      :class="dragActive
        ? 'border-primary-400 bg-primary-50/70 dark:border-primary-500 dark:bg-primary-900/20'
        : 'border-gray-300 bg-gray-50 dark:border-dark-600 dark:bg-dark-800'"
      @dragenter.prevent="!disabled && dragDepth++"
      @dragover.prevent
      @dragleave.prevent="dragDepth = Math.max(0, dragDepth - 1)"
      @drop.prevent="drop"
    >
      <div class="min-w-0">
        <div class="truncate text-sm text-gray-700 dark:text-dark-200" :title="fileListTitle">
          {{ selectedLabel || emptyText || t('common.chooseFile') }}
        </div>
        <div v-if="hint" class="text-xs text-gray-500 dark:text-dark-400">
          {{ hint }}<span v-if="files.length > 1"> · {{ fileListTitle }}</span>
        </div>
      </div>
      <button type="button" class="btn btn-secondary shrink-0" :disabled="disabled" @click="fileInput?.click()">
        {{ t('common.chooseFile') }}
      </button>
    </div>
    <input ref="fileInput" type="file" class="hidden" :accept="accept" :multiple="multiple" :disabled="disabled" :aria-label="label || t('common.chooseFile')" @change="change" />
  </div>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
const props = withDefaults(defineProps<{
  files: File[]
  accept: string
  label?: string
  hint?: string
  emptyText?: string
  multiple?: boolean
  disabled?: boolean
}>(), { multiple: false, disabled: false })
const emit = defineEmits<{ select: [files: File[]] }>()
const { t } = useI18n()
const fileInput = ref<HTMLInputElement | null>(null)
const dragDepth = ref(0)
const dragActive = computed(() => dragDepth.value > 0)
const fileListTitle = computed(() => props.files.map(file => file.name).join(', '))
const selectedLabel = computed(() => props.files.length > 1 ? t('admin.accounts.selectedCount', { count: props.files.length }) : props.files[0]?.name || '')
function select(files: FileList | null | undefined) {
  if (props.disabled) return
  const picked = Array.from(files || [])
  emit('select', props.multiple ? picked : picked.slice(0, 1))
}
function change(event: Event) {
  const input = event.target as HTMLInputElement
  select(input.files)
  input.value = ''
}
function drop(event: DragEvent) {
  dragDepth.value = 0
  select(event.dataTransfer?.files)
}
watch(() => props.disabled, disabled => { if (disabled) dragDepth.value = 0 })
</script>
