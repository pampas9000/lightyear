<template>
    <button
        @click="toggleTheme"
        class="group w-8 h-8 shrink-0 flex items-center justify-center rounded-md text-ink-muted hover:text-ink hover:bg-surface-2 transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40 cursor-pointer"
        id="theme-switcher">
        <!-- Render both states in markup and toggle via .dark so SSR and client hydration always match. -->
        <Sun class="hidden dark:block w-4 h-4 shrink-0" stroke-width="1.75" />
        <Moon class="block dark:hidden w-4 h-4 shrink-0" stroke-width="1.75" />
        <span class="sr-only hidden dark:inline">{{ $t('common.light_mode') }}</span>
        <span class="sr-only inline dark:hidden">{{ $t('common.dark_mode') }}</span>
    </button>
</template>

<script setup lang="ts">
import { useColorMode } from '@vueuse/core'
import { Sun, Moon } from '@lucide/vue'

const colorMode = useColorMode({
    modes: {
        light: 'light',
        dark: 'dark'
    }
})

const toggleTheme = () => {
    colorMode.value = colorMode.value === 'dark' ? 'light' : 'dark'
}
</script>
