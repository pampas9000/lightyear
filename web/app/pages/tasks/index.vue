<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { describe } from '~/lib/image-options'
import type { Task, TaskStatus } from '~/lib/types/task'
import { useTaskList, useTaskMutations } from '~/composables/queries/tasks'
import { useProjects } from '~/composables/queries/projects'
import { renderState } from '~/composables/queries/prefetch'
import { groupItems, itemCount, ITEMS_EXPANDED_UP_TO } from '~/lib/task-items'
import TaskItemRows from '~/components/task/TaskItemRows.vue'
import {
    Activity, Clock, CheckCircle2, AlertCircle,
    Plus, Loader2, Calendar, RotateCcw,
    Database, Cpu, Video, FileVideo, FileImage,
    Check, MoreVertical, FileX, Filter, Search,
    ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight,
    ArrowUpRight, FolderKanban, Globe, KeyRound, Bot
} from '@lucide/vue'
import {
    Card,
    CardContent,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
    Select,
    SelectContent,
    SelectGroup,
    SelectItem,
    SelectLabel,
    SelectTrigger,
    SelectValue,
} from '@/components/ui/select'
import {
    Pagination,
    PaginationEllipsis,
    PaginationFirst,
    PaginationItem,
    PaginationLast,
    PaginationList,
    PaginationNext,
    PaginationPrev,
} from '@/components/ui/pagination'

import { toast } from 'vue-sonner'

useHead({
    title: $t('nav.tasks') + ' | Transcoder',
})

const searchQuery = ref("")
const retryingTasks = ref<Record<string, boolean>>({})

// Pagination & Filtering state
const currentPage = ref(1)
const itemsPerPage = 12
const statusFilter = ref("ALL")

// The project filter lives in the URL (?project=), so a filtered list can be
// linked to and survives going back from a task. With one project there is
// nothing to switch between, and the switcher is hidden.
const ALL_PROJECTS = 'all'
const route = useRoute()
const router = useRouter()
const projectsQuery = useProjects()
const projects = computed(() => projectsQuery.data.value ?? [])
const multiProject = computed(() => projects.value.length > 1)
const projectFilter = computed<string>({
    get: () => (typeof route.query.project === 'string' && route.query.project) || ALL_PROJECTS,
    set: (value) => {
        const { project: _drop, ...rest } = route.query
        void router.replace({ query: value === ALL_PROJECTS ? rest : { ...rest, project: value } })
    },
})
const selectedProject = computed(() =>
    projectFilter.value === ALL_PROJECTS ? undefined : projectFilter.value,
)
const projectName = (id: string) => projects.value.find(p => p.id === id)?.name
const newTaskLink = computed(() =>
    selectedProject.value ? { path: '/tasks/new', query: { project: selectedProject.value } } : '/tasks/new',
)

// A new filter starts from its first page.
watch([statusFilter, projectFilter], () => {
    currentPage.value = 1
})

const listQuery = useTaskList(() => ({
    page: currentPage.value,
    limit: itemsPerPage,
    status: statusFilter.value === 'ALL' ? undefined : statusFilter.value,
    projectId: selectedProject.value,
}))
const tasks = computed<Task[] | null>(() => listQuery.data.value?.items ?? null)
const totalTasks = computed(() => listQuery.data.value?.total ?? 0)
// The previous page stays in the cache while the next loads, but the list
// shows the spinner as it always has.
const listState = renderState(listQuery)
const loading = computed(() => listState.loading.value || listQuery.isPlaceholderData.value)

const { retry } = useTaskMutations()

// Tasks with several items list one row per item; more than
// ITEMS_EXPANDED_UP_TO start collapsed. A toggle overrides the default.
const expandedTasks = ref<Record<string, boolean>>({})
const isExpanded = (task: Task) => expandedTasks.value[task.id] ?? itemCount(task) <= ITEMS_EXPANDED_UP_TO
const singleItemName = (task: Task) => (itemCount(task) === 1 ? groupItems(task.jobs ?? [])[0]?.name : undefined)

// Where a task came from: the console, or an API key over /v1 or MCP.
const sourceLabel = (task: Task) => {
    const key = task.api_key?.name
    switch (task.source) {
        case 'api': return key ? $t('tasks.source_api_key', { name: key }) : $t('tasks.source_api')
        case 'mcp': return key ? $t('tasks.source_mcp_key', { name: key }) : $t('tasks.source_mcp')
        default: return $t('tasks.source_web')
    }
}

const retryTask = async (taskObj: Task) => {
    retryingTasks.value[taskObj.id] = true
    try {
        await retry.mutateAsync({ taskId: taskObj.id, body: {} })
        toast.success($t('task_detail.toast_retry_success'))
    } catch (err: any) {
        console.error('Failed to retry task:', err)
        toast.error(err.data?.message || $t('task_detail.toast_retry_failed'))
    } finally {
        retryingTasks.value[taskObj.id] = false
    }
}

const getStatusStyle = (status: TaskStatus | string) => {
    switch (status) {
        case 'COMPLETED': return 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border border-emerald-500/20'
        case 'FAILED': return 'bg-rose-500/10 text-rose-600 dark:text-rose-400 border border-rose-500/20'
        case 'CANCELLED': return 'bg-surface-2 text-ink-subtle border border-hairline'
        case 'PARTIALLY_FAILED': return 'bg-orange-500/10 text-orange-600 dark:text-orange-400 border border-orange-500/20'
        case 'PROCESSING': return 'bg-primary-soft text-primary-soft-foreground border border-primary/20'
        case 'PENDING': return 'bg-amber-500/10 text-amber-600 dark:text-amber-400 border border-amber-500/20'
        default: return 'bg-surface-2 text-ink-subtle border border-hairline'
    }
}

const { time, relative } = useTime()

const getTaskSummaryLabel = (task: Task) => {
    if (!task.jobs || task.jobs.length === 0 || !task.jobs[0]) return 'UNKNOWN'
    const first = describe(task.jobs[0].options, task.jobs[0].target)
    const distinctFormats = Array.from(new Set(task.jobs.map(j => j.options?.format?.toUpperCase()).filter(Boolean)))
    const hasMulti = task.jobs.some(j => (j.output_index ?? 0) > 0 || !!j.output_name)
    if (hasMulti && distinctFormats.length > 1) return distinctFormats.join(' + ')
    return first
}

const getTaskCompressionBadge = (task: Task) => {
    if (task.status !== 'COMPLETED' || !task.jobs || task.jobs.length === 0) return null
    const srcSizes = new Map<string, number>()
    let totalOut = 0
    for (const j of task.jobs) {
        if (j.status !== 'COMPLETED') continue
        const src = j.compression?.source_bytes ?? j.source_file?.size ?? 0
        const out = j.compression?.output_bytes ?? j.output_file?.size ?? 0
        if (src > 0 && out > 0) {
            if (!srcSizes.has(j.source_file_id)) srcSizes.set(j.source_file_id, src)
            totalOut += out
        }
    }
    let totalSrc = 0
    for (const sz of srcSizes.values()) totalSrc += sz
    if (totalSrc <= 0 || totalOut <= 0) return null
    const larger = totalOut > totalSrc
    const pct = Math.round((Math.abs(totalSrc - totalOut) / totalSrc) * 100)
    return { larger, label: `${larger ? '+' : '-'}${pct}%` }
}

const getTaskProgress = (task: Task) => {
    if (!task.jobs || task.jobs.length === 0) return 0
    const sum = task.jobs.reduce((acc, job) => acc + (job.progress || 0), 0)
    return Math.round(sum / task.jobs.length)
}

const getTaskCompletedCount = (task: Task) => {
    return task.jobs?.filter(j => j.status === 'COMPLETED').length || 0
}

const getTaskFailedCount = (task: Task) => {
    return task.jobs?.filter(j => j.status === 'FAILED').length || 0
}

const getTaskDominantErrorCode = (task: Task) => {
    const failedJobs = task.jobs?.filter(j => j.status === 'FAILED') || []
    if (failedJobs.length === 0 || !failedJobs[0]) return null
    return failedJobs[0].error_code || null
}

const getMediaFlow = (task: Task) => {
    if (!task.jobs || task.jobs.length === 0) return { source: 'unknown', target: 'unknown' }
    
    const isImageExt = (ext: string) => ['png', 'jpg', 'jpeg', 'webp', 'avif', 'jxl', 'gif', 'apng', 'heic', 'heif'].includes(ext.toLowerCase())
    const isVideoExt = (ext: string) => ['mp4', 'mkv', 'webm', 'mov', 'avi', 'flv'].includes(ext.toLowerCase())
    
    let hasImageInput = false
    let hasVideoInput = false
    let hasImageOutput = false
    let hasVideoOutput = false
    
    task.jobs.forEach(job => {
        const inputExt = job.source_file?.name?.split('.').pop() || ''
        if (isImageExt(inputExt)) hasImageInput = true
        if (isVideoExt(inputExt)) hasVideoInput = true
        
        const targetFmt = job.options?.format || ''
        if (isImageExt(targetFmt)) hasImageOutput = true
        if (isVideoExt(targetFmt)) hasVideoOutput = true
    })
    
    const source = (hasImageInput && hasVideoInput) ? 'mixed' : (hasImageInput ? 'image' : (hasVideoInput ? 'video' : 'unknown'))
    const target = (hasImageOutput && hasVideoOutput) ? 'mixed' : (hasImageOutput ? 'image' : (hasVideoOutput ? 'video' : 'unknown'))
    
    return { source, target }
}
</script>

<template>
    <div class="w-full max-w-7xl mx-auto space-y-5 pb-12 font-sans">
        <!-- Top Header Bar (WASM Local Transcoding Sandbox Style) -->
        <header class="flex flex-wrap items-center justify-between gap-4">
            <div>
                <h1 class="text-xl font-semibold tracking-tight text-ink">{{ $t('dashboard.title') }}</h1>
                <p class="mt-1 text-sm text-ink-subtle tabular-nums">{{ totalTasks }} {{ $t('nav.tasks') }}</p>
                <p class="mt-0.5 text-xs text-ink-subtle">{{ $t('tasks.records_note') }}</p>
            </div>
            <div class="flex items-center gap-2">
                <Select v-if="multiProject" v-model="projectFilter">
                    <SelectTrigger class="w-[200px] h-8 text-xs text-ink cursor-pointer" :aria-label="$t('tasks.project_label')">
                        <FolderKanban class="w-3.5 h-3.5 mr-1.5 text-ink-subtle" />
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent class="bg-popover border-hairline rounded-lg text-ink shadow-md">
                        <SelectGroup>
                            <SelectItem :value="ALL_PROJECTS" class="text-xs font-medium cursor-pointer">{{ $t('tasks.all_projects') }}</SelectItem>
                            <SelectItem v-for="p in projects" :key="p.id" :value="p.id" class="text-xs font-medium cursor-pointer">
                                {{ p.name }}
                            </SelectItem>
                        </SelectGroup>
                    </SelectContent>
                </Select>
                <NuxtLink :to="newTaskLink">
                    <Button size="sm" class="h-8 px-3 text-xs gap-1.5 cursor-pointer">
                        <Plus class="w-3.5 h-3.5" stroke-width="2.25" />
                        <span>{{ $t('nav.new_task') }}</span>
                    </Button>
                </NuxtLink>
            </div>
        </header>

        <!-- Filters & Search Toolbar (Local Transcoding Action Toolbar) -->
        <div class="flex flex-col sm:flex-row gap-2.5 justify-between items-center p-0">
            <div class="flex items-center w-full sm:w-80 relative">
                <Search class="w-3.5 h-3.5 text-ink-subtle absolute left-2.5" />
                <Input v-model="searchQuery" type="text" :placeholder="$t('tasks.search_placeholder')"
                    class="w-full pl-8 h-8 text-xs rounded-md" />
            </div>
            <div class="flex gap-2 w-full sm:w-auto items-center justify-end">
                <Select v-model="statusFilter">
                    <SelectTrigger class="w-[160px] h-8 text-xs text-ink cursor-pointer">
                        <Filter class="w-3.5 h-3.5 mr-1.5 text-ink-subtle" />
                        <SelectValue :placeholder="$t('tasks.status_placeholder')" />
                    </SelectTrigger>
                    <SelectContent class="bg-popover border-hairline rounded-lg text-ink shadow-md">
                        <SelectGroup>
                            <SelectItem value="ALL" class="text-xs font-medium cursor-pointer">{{ $t('tasks.all_statuses') }}</SelectItem>
                            <SelectItem value="PENDING" class="text-xs font-medium cursor-pointer">{{ $t('status.PENDING') }}</SelectItem>
                            <SelectItem value="PROCESSING" class="text-xs font-medium cursor-pointer">{{ $t('status.PROCESSING') }}</SelectItem>
                            <SelectItem value="COMPLETED" class="text-xs font-medium cursor-pointer">{{ $t('status.COMPLETED') }}</SelectItem>
                            <SelectItem value="FAILED" class="text-xs font-medium cursor-pointer">{{ $t('status.FAILED') }}</SelectItem>
                            <SelectItem value="PARTIALLY_FAILED" class="text-xs font-medium cursor-pointer">{{ $t('status.PARTIALLY_FAILED') }}</SelectItem>
                        </SelectGroup>
                    </SelectContent>
                </Select>
            </div>
        </div>

        <!-- High Density Task List Table/Rows (Local Transcoding Design Style) -->
        <div class="border border-hairline shadow-xs overflow-hidden rounded-xl bg-surface-1">
            <!-- Loading -->
            <div v-if="loading" class="p-16 flex flex-col items-center justify-center space-y-2">
                <Loader2 class="h-6 w-6 text-primary animate-spin" />
                <p class="text-xs text-ink-subtle">{{ $t('dashboard.loading_tasks') }}</p>
            </div>

            <!-- Display Task List (Compact Rows) -->
            <div v-else-if="tasks && tasks.length > 0" class="flex flex-col">
                <div class="divide-y divide-hairline">
                    <div v-for="task in tasks" :key="task.id">
                    <NuxtLink
                        :to="'/tasks/' + task.id"
                        class="px-5 py-3 flex items-center gap-4 hover:bg-surface-2 transition-colors group cursor-pointer block"
                    >
                        <!-- Dynamic Flow Icon -->
                        <div class="w-9 h-9 rounded-lg bg-surface-2 flex items-center justify-center text-ink-subtle shrink-0">
                            <Loader2 v-if="task.status === 'PROCESSING' || task.status === 'PENDING'" class="w-4 h-4 text-primary animate-spin" />
                            <FileImage v-else-if="getMediaFlow(task).target === 'image'" class="w-4 h-4 text-ink-subtle" stroke-width="1.8" />
                            <FileVideo v-else class="w-4 h-4 text-ink-subtle" stroke-width="1.8" />
                        </div>

                        <!-- Main Task Flow Info -->
                        <div class="flex-1 min-w-0 flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                            <!-- Left: Task ID & Format Capsule -->
                            <div class="min-w-0 space-y-1">
                                <div class="flex items-center gap-2">
                                    <span class="text-xs font-mono font-medium text-ink">
                                        Task-{{ task.id.substring(0, 8) }}
                                    </span>
                                    <span class="text-[11px] text-ink-subtle tabular-nums">
                                        {{ time(task.created_at) }}
                                    </span>
                                    <span v-if="singleItemName(task)" class="text-xs text-ink-muted truncate max-w-[16rem]" :title="singleItemName(task)">
                                        {{ singleItemName(task) }}
                                    </span>
                                </div>
                                <div class="flex items-center gap-2 text-xs text-ink-subtle font-medium flex-wrap">
                                    <span class="font-medium text-ink-muted bg-surface-2 px-1.5 py-0.5 rounded text-[10px] font-mono uppercase">
                                        {{ getTaskSummaryLabel(task) }}
                                    </span>
                                    <span
                                        v-if="getTaskCompressionBadge(task)"
                                        class="px-1.5 py-0.5 rounded text-[10px] font-mono font-semibold"
                                        :class="getTaskCompressionBadge(task)?.larger ? 'bg-amber-500/10 text-amber-600 dark:text-amber-400' : 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'"
                                    >
                                        {{ getTaskCompressionBadge(task)?.label }}
                                    </span>
                                    <div class="w-1 h-1 rounded-full bg-hairline-strong"></div>
                                    <span class="text-xs text-ink-subtle font-mono">
                                        {{ $t('tasks.files_count', { count: itemCount(task) }) }}
                                    </span>
                                    <div class="w-1 h-1 rounded-full bg-hairline-strong"></div>
                                    <span class="inline-flex items-center gap-1 text-[11px] text-ink-subtle" data-testid="task-source">
                                        <KeyRound v-if="task.source === 'api'" class="w-3 h-3" />
                                        <Bot v-else-if="task.source === 'mcp'" class="w-3 h-3" />
                                        <Globe v-else class="w-3 h-3" />
                                        {{ sourceLabel(task) }}
                                    </span>
                                    <template v-if="multiProject && !selectedProject && projectName(task.project_id)">
                                        <div class="w-1 h-1 rounded-full bg-hairline-strong"></div>
                                        <span class="inline-flex items-center gap-1 text-[11px] text-ink-subtle">
                                            <FolderKanban class="w-3 h-3" />
                                            {{ projectName(task.project_id) }}
                                        </span>
                                    </template>
                                    <div class="w-1 h-1 rounded-full bg-hairline-strong"></div>
                                    <span class="font-mono text-xs">
                                        {{ task.status === 'COMPLETED' ? $t('tasks.completed_time', { time: relative(task.updated_at) }) : $t('tasks.started_time', { time: relative(task.created_at) }) }}
                                    </span>
                                </div>
                            </div>

                            <!-- Middle: Processing Progress (if active) -->
                            <div v-if="task.status === 'PROCESSING'" class="flex items-center gap-2 w-44 shrink-0" @click.stop.prevent>
                                <div class="flex-1 h-1.5 bg-surface-3 rounded-full overflow-hidden">
                                    <div class="h-full bg-primary rounded-full animate-progress" :style="{ width: `${getTaskProgress(task)}%` }"></div>
                                </div>
                                <span class="text-[10px] font-mono font-bold text-primary shrink-0">{{ getTaskProgress(task) }}%</span>
                            </div>

                            <!-- Failed notice if errors -->
                            <div v-if="task.status === 'FAILED' || task.status === 'PARTIALLY_FAILED'" class="flex items-center gap-1.5 shrink-0 font-mono">
                                <span class="flex items-center gap-1 text-rose-600 dark:text-rose-400 font-bold text-xs">
                                    <AlertCircle class="w-3.5 h-3.5" />
                                    <span>{{ $t('tasks.failed_count', { count: getTaskFailedCount(task) }) }}</span>
                                </span>
                                <span v-if="getTaskDominantErrorCode(task)" class="text-[10px] font-mono px-1.5 py-0.2 rounded bg-rose-500/10 text-rose-600 dark:text-rose-400 border border-rose-500/20">
                                    {{ getTaskDominantErrorCode(task) }}
                                </span>
                            </div>
                        </div>

                        <!-- Right: Status Badge & Link Icon -->
                        <div class="flex items-center gap-2.5 shrink-0" @click.stop.prevent>
                            <button
                                v-if="task.status === 'FAILED' || task.status === 'PARTIALLY_FAILED'"
                                @click="retryTask(task)"
                                :disabled="retryingTasks[task.id]"
                                class="h-7 px-2.5 rounded-lg bg-rose-500/10 hover:bg-rose-500/20 text-rose-600 dark:text-rose-400 border border-rose-500/20 text-xs font-bold flex items-center gap-1.5 transition-all cursor-pointer disabled:opacity-50 active:scale-95 shadow-2xs"
                                :title="$t('task_detail.retry_failed_jobs')"
                            >
                                <Loader2 v-if="retryingTasks[task.id]" class="w-3 h-3 animate-spin" />
                                <RotateCcw v-else class="w-3 h-3 stroke-[2.2]" />
                                <span>重试</span>
                            </button>
                            <Badge variant="secondary"
                                class="rounded-full text-[11px] font-medium px-2 py-0.5 border"
                                :class="getStatusStyle(task.status)">
                                <Check v-if="task.status === 'COMPLETED'" class="w-3 h-3 mr-1 text-emerald-600 dark:text-emerald-400" stroke-width="2.5" />
                                <div v-else-if="task.status === 'PROCESSING'" class="w-1.5 h-1.5 rounded-full bg-primary mr-1.5 animate-pulse"></div>
                                {{ $t('status.' + task.status) }}
                            </Badge>
                            <ArrowUpRight class="w-4 h-4 text-ink-subtle group-hover:text-primary transition-colors" />
                        </div>
                    </NuxtLink>
                    <TaskItemRows v-if="itemCount(task) > 1" :jobs="task.jobs ?? []" :task-id="task.id"
                        :expanded="isExpanded(task)" @update:expanded="v => (expandedTasks[task.id] = v)" />
                    </div>
                </div>

                <!-- Compact Pagination Footer -->
                <div class="px-5 py-3 border-t border-hairline flex flex-col sm:flex-row gap-3 items-center justify-between">
                    <div class="text-xs font-mono font-medium text-ink-subtle whitespace-nowrap">
                        {{ $t('tasks.showing', { from: (currentPage - 1) * itemsPerPage + 1, to: Math.min(currentPage * itemsPerPage, totalTasks), total: totalTasks }) }}
                    </div>
                    <Pagination :total="totalTasks" :sibling-count="1" show-edges
                        :default-page="1" :items-per-page="itemsPerPage" v-model:page="currentPage">
                        <PaginationList v-slot="{ items }" class="flex items-center gap-1">
                            <PaginationFirst class="w-7 h-7 p-0 rounded-md cursor-pointer border-hairline hover:bg-surface-2" size="icon">
                                <ChevronsLeft class="w-3.5 h-3.5" />
                            </PaginationFirst>
                            <PaginationPrev class="w-7 h-7 p-0 rounded-md cursor-pointer border-hairline hover:bg-surface-2" size="icon">
                                <ChevronLeft class="w-3.5 h-3.5" />
                            </PaginationPrev>
                            <template v-for="(item, index) in items">
                                <PaginationItem v-if="item.type === 'page'" :key="index" :value="item.value"
                                    :isActive="item.value === currentPage"
                                    class="w-7 h-7 rounded-md cursor-pointer font-bold font-mono text-xs transition-all"
                                    :class="item.value === currentPage ? 'bg-primary text-primary-foreground hover:bg-primary-hover border-none shadow-xs' : 'border border-hairline hover:bg-surface-2'">
                                    {{ item.value }}
                                </PaginationItem>
                                <PaginationEllipsis v-else :key="item.type" :index="index"
                                    class="w-7 h-7 flex items-center justify-center text-ink-subtle text-xs font-mono" />
                            </template>
                            <PaginationNext class="w-7 h-7 p-0 rounded-md cursor-pointer border-hairline hover:bg-surface-2" size="icon">
                                <ChevronRight class="w-3.5 h-3.5" />
                            </PaginationNext>
                            <PaginationLast class="w-7 h-7 p-0 rounded-md cursor-pointer border-hairline hover:bg-surface-2" size="icon">
                                <ChevronsRight class="w-3.5 h-3.5" />
                            </PaginationLast>
                        </PaginationList>
                    </Pagination>
                </div>
            </div>

            <!-- Empty State -->
            <div v-else class="p-12 flex flex-col items-center justify-center text-center">
                <div class="w-10 h-10 rounded-full bg-surface-2 flex items-center justify-center mb-3">
                    <FileX class="w-5 h-5 text-ink-subtle" />
                </div>
                <h3 class="text-sm font-semibold text-ink mb-1">{{ $t('dashboard.no_tasks') }}</h3>
                <p class="text-xs text-ink-subtle max-w-xs mx-auto mb-4">
                    {{ $t('dashboard.no_tasks_desc') }}
                </p>
                <NuxtLink :to="newTaskLink">
                    <Button size="sm" class="bg-primary hover:bg-primary-hover text-primary-foreground font-semibold px-4 h-8 text-xs rounded-lg transition-all cursor-pointer shadow-xs">
                        {{ $t('dashboard.create_first') }}
                    </Button>
                </NuxtLink>
            </div>
        </div>
    </div>
</template>

<style scoped>
@keyframes progress {
    0% {
        transform: translateX(-100%);
    }

    100% {
        transform: translateX(0);
    }
}

.animate-progress {
    animation: progress 2s ease-out forwards;
}
</style>
