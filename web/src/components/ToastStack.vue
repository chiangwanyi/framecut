<script setup>
import { CircleCheck, CircleX, Info, X } from '@lucide/vue'
import { dismissToast, store } from '../store'

const iconMap = { success: CircleCheck, error: CircleX, info: Info }
const styleMap = {
  success: 'border-mint-400/30 bg-[#0c1e1b]/95 text-mint-100',
  error: 'border-red-400/30 bg-[#231012]/95 text-red-100',
  info: 'border-white/12 bg-ink-800/95 text-cream/90',
}
const iconStyle = {
  success: 'text-mint-400',
  error: 'text-red-300',
  info: 'text-white/55',
}
</script>

<template>
  <Teleport to="body">
    <div class="pointer-events-none fixed inset-x-3 bottom-4 z-[120] flex flex-col-reverse gap-2 sm:inset-x-auto sm:bottom-auto sm:right-5 sm:top-[72px] sm:w-[min(360px,calc(100vw-24px))] sm:flex-col">
      <div
        v-for="t in store.toasts"
        :key="t.id"
        class="pointer-events-auto flex animate-floatIn items-start gap-2.5 rounded-xl border px-3.5 py-3 shadow-2xl backdrop-blur-xl"
        :class="styleMap[t.type] || styleMap.info"
        role="status"
      >
        <component :is="iconMap[t.type] || Info" :size="16" class="mt-0.5 shrink-0" :class="iconStyle[t.type] || iconStyle.info" />
        <p class="min-w-0 flex-1 break-words text-[12px] leading-relaxed">{{ t.message }}</p>
        <button
          type="button"
          class="shrink-0 rounded-md p-0.5 opacity-50 transition hover:bg-white/10 hover:opacity-100"
          aria-label="关闭提示"
          @click="dismissToast(t.id)"
        >
          <X :size="13" />
        </button>
      </div>
    </div>
  </Teleport>
</template>
