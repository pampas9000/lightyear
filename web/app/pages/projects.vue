<script setup lang="ts">
import { ref, computed, watch, nextTick } from 'vue'
import { useAuth } from '~/composables/useAuth'
import { parseApiError } from '~/composables/useApi'
import { useProjectMutations } from '~/composables/queries/projects'
import { useCurrentProject } from '~/composables/useCurrentProject'
import { renderState } from '~/composables/queries/prefetch'
import type { Project } from '~/lib/types/project'
import { FolderKanban, Plus, Loader2, Copy, Check, Pencil, Trash2, X } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Badge } from '@/components/ui/badge'
import {
    Dialog,
    DialogContent,
    DialogHeader,
    DialogTitle,
    DialogDescription,
    DialogFooter,
} from '@/components/ui/dialog'
import { toast } from 'vue-sonner'

const { t } = useI18n()

useHead({
    title: t('projects.title') + ' | Lightyear',
})

const { isAuthenticated, showAuthModal } = useAuth()

const { projectsQuery, projects, currentId, select } = useCurrentProject()
const { loading } = renderState(projectsQuery)
watch(() => projectsQuery.error.value, (err) => {
    if (err) toast.error(parseApiError(err).userMessage)
})
const { create, rename, remove } = useProjectMutations()

const { dateTime: formatDate } = useTime()

// Create
const newName = ref('')
const creating = computed(() => create.isPending.value)
const canCreate = computed(() => newName.value.trim() !== '' && !creating.value)
const createProject = async () => {
    if (!canCreate.value) return
    try {
        await create.mutateAsync(newName.value.trim())
        newName.value = ''
        toast.success(t('projects.toast_created'))
    } catch (err) {
        toast.error(parseApiError(err).userMessage)
    }
}

// Rename, one project at a time
const editingId = ref<string | null>(null)
const editName = ref('')
const startRename = async (p: Project) => {
    editingId.value = p.id
    editName.value = p.name
    await nextTick()
    const input = document.getElementById('project-rename')
    if (input instanceof HTMLInputElement) input.select()
}
const saveRename = async (p: Project) => {
    const name = editName.value.trim()
    if (name === '' || name === p.name) {
        editingId.value = null
        return
    }
    try {
        await rename.mutateAsync({ id: p.id, name })
        editingId.value = null
        toast.success(t('projects.toast_renamed'))
    } catch (err) {
        toast.error(parseApiError(err).userMessage)
    }
}

// Delete
const deleteTarget = ref<Project | null>(null)
const deleting = computed(() => remove.isPending.value)
const deleteProject = async () => {
    const target = deleteTarget.value
    if (!target) return
    try {
        const wasCurrent = target.id === currentId.value
        await remove.mutateAsync(target.id)
        // The current project is gone: work in the default one again.
        const fallback = projects.value.find(p => p.is_default)
        if (wasCurrent && fallback) select(fallback.id)
        toast.success(t('projects.toast_deleted'))
        deleteTarget.value = null
    } catch (err) {
        // The server says why (tasks, an active key); the dialog closes so
        // the user can act on it.
        toast.error(parseApiError(err).userMessage)
        deleteTarget.value = null
    }
}

// Copy an id for project_id in API and MCP requests.
const copiedId = ref<string | null>(null)
const copyId = async (id: string) => {
    try {
        await navigator.clipboard.writeText(id)
        copiedId.value = id
        setTimeout(() => { if (copiedId.value === id) copiedId.value = null }, 1500)
    } catch {
        toast.error(t('api_keys.toast_copy_failed'))
    }
}
</script>

<template>
    <div class="w-full max-w-4xl mx-auto space-y-6 pb-12 font-sans">
        <header>
            <h1 class="text-xl font-semibold tracking-tight text-ink">{{ $t('projects.title') }}</h1>
            <p class="mt-1 text-sm text-ink-subtle max-w-2xl">{{ $t('projects.description') }}</p>
        </header>

        <div v-if="!isAuthenticated && !loading"
            class="border border-hairline rounded-xl bg-surface-1 p-10 flex flex-col items-center gap-3 text-center">
            <FolderKanban class="w-6 h-6 text-ink-subtle" stroke-width="1.75" />
            <p class="text-sm text-ink-subtle">{{ $t('projects.sign_in_required') }}</p>
            <Button size="sm" variant="outline" class="cursor-pointer" @click="showAuthModal = true">{{ $t('common.login') }}</Button>
        </div>

        <template v-else>
            <!-- Create -->
            <form class="rounded-xl border border-hairline bg-surface-1 p-4 flex flex-col sm:flex-row sm:items-center gap-2.5"
                @submit.prevent="createProject">
                <Label for="project-name" class="sr-only">{{ $t('projects.name_label') }}</Label>
                <Input id="project-name" v-model="newName" maxlength="64" autocomplete="off"
                    :placeholder="$t('projects.name_placeholder')" class="h-9 text-sm flex-1 max-w-md" />
                <Button type="submit" size="sm" class="h-9 px-3.5 gap-1.5 cursor-pointer shrink-0 sm:ml-auto" :disabled="!canCreate">
                    <Loader2 v-if="creating" class="w-3.5 h-3.5 animate-spin" />
                    <Plus v-else class="w-3.5 h-3.5" stroke-width="2.25" />
                    {{ $t('projects.create_button') }}
                </Button>
            </form>

            <!-- List -->
            <section class="rounded-xl border border-hairline bg-surface-1 overflow-hidden">
                <div class="px-5 py-3.5 border-b border-hairline">
                    <h2 class="text-sm font-semibold text-ink">{{ $t('projects.list_title') }}</h2>
                    <p class="mt-0.5 text-xs text-ink-subtle">{{ $t('projects.delete_rule') }}</p>
                </div>
                <div v-if="loading" class="p-10 flex justify-center">
                    <Loader2 class="h-5 w-5 text-primary animate-spin" />
                </div>
                <ul v-else class="divide-y divide-hairline">
                    <li v-for="p in projects" :key="p.id" class="px-5 py-3.5 flex flex-col sm:flex-row sm:items-center gap-3">
                        <span
                            class="w-8 h-8 rounded-lg flex items-center justify-center text-xs font-semibold shrink-0 border"
                            :class="p.id === currentId
                                ? 'bg-primary-soft text-primary-soft-foreground border-primary/15'
                                : 'bg-surface-2 text-ink-muted border-hairline'">
                            {{ p.name.trim().charAt(0).toUpperCase() }}
                        </span>
                        <div class="min-w-0 flex-1 space-y-1">
                            <form v-if="editingId === p.id" class="flex items-center gap-2 max-w-sm"
                                @submit.prevent="saveRename(p)">
                                <Input id="project-rename" v-model="editName" maxlength="64" autocomplete="off"
                                    :aria-label="$t('projects.name_label')" class="h-8 text-sm"
                                    @keydown.esc="editingId = null" />
                                <Button type="submit" size="sm" class="h-8 cursor-pointer" :disabled="rename.isPending.value">
                                    <Loader2 v-if="rename.isPending.value" class="w-3.5 h-3.5 animate-spin" />
                                    <Check v-else class="w-3.5 h-3.5" />
                                    <span class="sr-only">{{ $t('projects.save') }}</span>
                                </Button>
                                <Button type="button" size="sm" variant="ghost" class="h-8 cursor-pointer" @click="editingId = null">
                                    <X class="w-3.5 h-3.5" />
                                    <span class="sr-only">{{ $t('common.cancel') }}</span>
                                </Button>
                            </form>
                            <div v-else class="flex flex-wrap items-center gap-2">
                                <span class="text-sm font-medium text-ink truncate">{{ p.name }}</span>
                                <Badge v-if="p.is_default" variant="secondary" class="text-[11px]">{{ $t('projects.default_badge') }}</Badge>
                                <Badge v-if="p.id === currentId" variant="secondary"
                                    class="text-[11px] bg-primary-soft text-primary-soft-foreground border-transparent">
                                    {{ $t('projects.current_badge') }}
                                </Badge>
                            </div>
                            <div class="text-xs text-ink-subtle tabular-nums flex flex-wrap items-center gap-x-2 gap-y-1">
                                <button type="button"
                                    class="inline-flex items-center gap-1 font-mono text-[11px] px-1.5 py-0.5 rounded bg-surface-2 text-ink-muted hover:text-ink transition-colors cursor-pointer whitespace-nowrap"
                                    :title="`${$t('projects.copy_id')}: ${p.id}`" @click="copyId(p.id)">
                                    <span>{{ p.id.slice(0, 8) }}…{{ p.id.slice(-4) }}</span>
                                    <Check v-if="copiedId === p.id" class="w-3 h-3 shrink-0 text-emerald-600 dark:text-emerald-400" />
                                    <Copy v-else class="w-3 h-3 shrink-0" />
                                </button>
                                <span class="whitespace-nowrap">{{ $t('api_keys.created_at', { date: formatDate(p.created_at) }) }}</span>
                            </div>
                        </div>
                        <div v-if="editingId !== p.id" class="flex flex-wrap items-center gap-2 shrink-0">
                            <Button v-if="p.id !== currentId" size="sm" variant="ghost"
                                class="h-8 px-2.5 text-xs cursor-pointer text-ink-muted hover:text-ink"
                                @click="select(p.id)">
                                {{ $t('projects.use_project') }}
                            </Button>
                            <Button size="sm" variant="outline" class="h-8 gap-1.5 cursor-pointer" @click="startRename(p)">
                                <Pencil class="w-3.5 h-3.5" />
                                {{ $t('projects.rename') }}
                            </Button>
                            <Button v-if="!p.is_default" size="sm" variant="outline"
                                class="h-8 gap-1.5 cursor-pointer text-rose-600 dark:text-rose-400 hover:text-rose-600"
                                @click="deleteTarget = p">
                                <Trash2 class="w-3.5 h-3.5" />
                                {{ $t('projects.delete') }}
                            </Button>
                        </div>
                    </li>
                </ul>
            </section>
        </template>

        <Dialog :open="deleteTarget !== null" @update:open="val => { if (!val) deleteTarget = null }">
            <DialogContent class="max-w-md bg-surface-1 border-hairline rounded-xl">
                <DialogHeader>
                    <DialogTitle class="text-sm font-semibold text-ink">{{ $t('projects.delete_title') }}</DialogTitle>
                    <DialogDescription class="text-xs text-ink-subtle">
                        {{ $t('projects.delete_description', { name: deleteTarget?.name ?? '' }) }}
                    </DialogDescription>
                </DialogHeader>
                <DialogFooter class="gap-2">
                    <Button size="sm" variant="outline" class="cursor-pointer" @click="deleteTarget = null">{{ $t('common.cancel') }}</Button>
                    <Button size="sm" variant="destructive" class="gap-1.5 cursor-pointer" :disabled="deleting" @click="deleteProject">
                        <Loader2 v-if="deleting" class="w-3.5 h-3.5 animate-spin" />
                        {{ $t('projects.delete') }}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    </div>
</template>
