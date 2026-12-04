<script setup lang="ts">
import { computed } from 'vue'
import { ChevronDown, ChevronRight, Link2 } from '@lucide/vue'
import { groupItems } from '~/lib/task-items'
import type { Job } from '~/lib/types/task'

// The rows of a task with several items: one per entry of the request's
// items (jobs grouped by item_index), each with its outputs' formats and
// statuses. The parent decides whether they start collapsed.
const props = defineProps<{
    jobs: Job[]
    taskId: string
}>()

const expanded = defineModel<boolean>('expanded', { required: true })

const items = computed(() => groupItems(props.jobs))

const statusDot = (status: string) => {
    switch (status) {
        case 'COMPLETED': return 'bg-emerald-500'
        case 'FAILED': return 'bg-rose-500'
        case 'PROCESSING': return 'bg-primary animate-pulse'
        case 'PENDING': return 'bg-amber-500'
        default: return 'bg-hairline-strong'
    }
}
</script>

<template>
    <div class="bg-surface-1">
        <button type="button"
            class="w-full pl-[4.25rem] pr-5 py-1.5 flex items-center gap-1.5 text-[11px] font-medium text-ink-subtle hover:text-ink hover:bg-surface-2 transition-colors cursor-pointer"
            :aria-expanded="expanded"
            @click="expanded = !expanded">
            <ChevronDown v-if="expanded" class="w-3.5 h-3.5" />
            <ChevronRight v-else class="w-3.5 h-3.5" />
            {{ expanded ? $t('tasks.hide_items', { count: items.length }) : $t('tasks.show_items', { count: items.length }) }}
        </button>
        <ul v-if="expanded" class="pb-1.5">
            <li v-for="item in items" :key="item.index">
                <NuxtLink :to="'/tasks/' + taskId"
                    class="pl-[4.25rem] pr-5 py-1.5 flex items-center gap-3 text-xs hover:bg-surface-2 transition-colors">
                    <span class="w-6 shrink-0 text-right font-mono text-[10px] text-ink-subtle tabular-nums">{{ item.index + 1 }}</span>
                    <span class="flex-1 min-w-0 flex items-center gap-1.5 text-ink-muted">
                        <Link2 v-if="item.url" class="w-3 h-3 shrink-0 text-ink-subtle" />
                        <span class="truncate" :title="item.url || item.name">{{ item.name }}</span>
                    </span>
                    <span class="flex items-center gap-2 shrink-0">
                        <span v-for="job in item.jobs" :key="job.id"
                            class="inline-flex items-center gap-1 font-mono text-[10px] uppercase text-ink-subtle"
                            :title="$t('status.' + job.status)">
                            <span class="w-1.5 h-1.5 rounded-full" :class="statusDot(job.status)"></span>
                            {{ job.options?.format }}
                        </span>
                    </span>
                </NuxtLink>
            </li>
        </ul>
    </div>
</template>
