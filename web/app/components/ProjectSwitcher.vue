<template>
    <div>
        <DropdownMenu>
            <DropdownMenuTrigger as-child>
                <SidebarMenuButton
                    class="group w-full h-10 flex items-center gap-2.5 px-2.5 rounded-lg border border-hairline bg-surface-1 text-ink hover:bg-surface-2 data-[state=open]:bg-surface-2 shadow-2xs transition-colors cursor-pointer group-data-[collapsible=icon]:h-9 group-data-[collapsible=icon]:w-9 group-data-[collapsible=icon]:mx-auto group-data-[collapsible=icon]:p-0 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:border-transparent group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:shadow-none"
                    :tooltip="tooltip">
                    <span
                        class="w-6 h-6 rounded-md bg-primary-soft text-primary-soft-foreground border border-primary/15 flex items-center justify-center text-xs font-semibold shrink-0">
                        <template v-if="currentInitial">{{ currentInitial }}</template>
                        <FolderKanban v-else class="w-3.5 h-3.5" stroke-width="2" />
                    </span>
                    <span class="text-sm font-medium truncate flex-1 text-left group-data-[collapsible=icon]:hidden">
                        {{ current?.name ?? '' }}
                    </span>
                    <ChevronsUpDown class="w-3.5 h-3.5 shrink-0 text-ink-subtle opacity-70 group-hover:opacity-100 group-data-[collapsible=icon]:hidden" />
                </SidebarMenuButton>
            </DropdownMenuTrigger>

            <DropdownMenuContent align="start" :side-offset="6"
                class="w-64 p-1.5 bg-popover border border-hairline shadow-md rounded-xl">
                <div v-if="current" class="flex items-center gap-2.5 px-2 py-2">
                    <span
                        class="w-7 h-7 rounded-md bg-primary-soft text-primary-soft-foreground border border-primary/15 flex items-center justify-center text-xs font-semibold shrink-0">
                        {{ currentInitial }}
                    </span>
                    <div class="min-w-0 flex-1 leading-tight">
                        <p class="text-sm font-semibold text-ink truncate">{{ current.name }}</p>
                        <p class="text-[11px] text-ink-subtle mt-0.5">{{ $t('projects.switch_to') }}</p>
                    </div>
                </div>
                <div v-else class="px-2 py-1.5 text-xs font-medium text-ink-subtle">{{ $t('projects.switch_to') }}</div>
                <DropdownMenuSeparator class="mx-1 my-1 bg-hairline" />
                <DropdownMenuRadioGroup :model-value="currentId" @update:model-value="choose">
                    <DropdownMenuRadioItem v-for="p in projects" :key="p.id" :value="p.id"
                        class="flex items-center gap-2 py-1.5 pl-8 pr-2 rounded-md cursor-pointer text-sm text-ink focus:bg-surface-2 data-[state=checked]:font-medium">
                        <template #indicator-icon>
                            <Check class="size-3.5 stroke-3 text-primary" />
                        </template>
                        <span
                            class="w-5 h-5 rounded-[5px] flex items-center justify-center text-[11px] font-semibold shrink-0"
                            :class="p.id === currentId ? 'bg-primary-soft text-primary-soft-foreground' : 'bg-surface-2 text-ink-muted'">
                            {{ p.name.charAt(0).toUpperCase() }}
                        </span>
                        <span class="truncate flex-1">{{ p.name }}</span>
                        <span v-if="p.is_default" class="text-[10px] text-ink-subtle shrink-0">{{ $t('projects.default_badge') }}</span>
                    </DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
                <DropdownMenuSeparator class="mx-1 my-1 bg-hairline" />
                <DropdownMenuItem class="flex items-center gap-2 px-2 py-1.5 text-sm text-ink focus:bg-surface-2 rounded-md cursor-pointer"
                    @select="creating = true">
                    <Plus class="w-3.5 h-3.5 shrink-0 text-ink-subtle" />
                    <span>{{ $t('projects.new_project') }}</span>
                </DropdownMenuItem>
                <DropdownMenuItem as-child class="flex items-center gap-2 px-2 py-1.5 text-sm text-ink focus:bg-surface-2 rounded-md cursor-pointer">
                    <NuxtLink to="/projects">
                        <Settings2 class="w-3.5 h-3.5 shrink-0 text-ink-subtle" />
                        <span>{{ $t('projects.manage') }}</span>
                    </NuxtLink>
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>

        <Dialog v-model:open="creating">
            <DialogContent class="max-w-sm bg-surface-1 border-hairline rounded-xl">
                <form class="space-y-4" @submit.prevent="createProject">
                    <DialogHeader>
                        <DialogTitle class="text-sm font-semibold text-ink">{{ $t('projects.create_title') }}</DialogTitle>
                        <DialogDescription class="text-xs text-ink-subtle">{{ $t('projects.create_switches') }}</DialogDescription>
                    </DialogHeader>
                    <div class="space-y-1.5">
                        <Label for="switcher-project-name" class="text-xs font-medium text-ink">{{ $t('projects.name_label') }}</Label>
                        <Input id="switcher-project-name" v-model="newName" maxlength="64" autocomplete="off"
                            :placeholder="$t('projects.name_placeholder')" class="h-8 text-sm" />
                    </div>
                    <DialogFooter class="gap-2">
                        <Button type="button" size="sm" variant="outline" class="cursor-pointer" @click="creating = false">{{ $t('common.cancel') }}</Button>
                        <Button type="submit" size="sm" class="gap-1.5 cursor-pointer" :disabled="!canCreate">
                            <Loader2 v-if="create.isPending.value" class="w-3.5 h-3.5 animate-spin" />
                            {{ $t('projects.create_button') }}
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Check, ChevronsUpDown, FolderKanban, Loader2, Plus, Settings2 } from '@lucide/vue'
import { toast } from 'vue-sonner'
import { useCurrentProject } from '~/composables/useCurrentProject'
import { useProjectMutations } from '~/composables/queries/projects'
import { parseApiError } from '~/composables/useApi'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SidebarMenuButton } from '@/components/ui/sidebar'
import {
    DropdownMenu,
    DropdownMenuTrigger,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuRadioGroup,
    DropdownMenuRadioItem,
} from '@/components/ui/dropdown-menu'
import {
    Dialog,
    DialogContent,
    DialogHeader,
    DialogTitle,
    DialogDescription,
    DialogFooter,
} from '@/components/ui/dialog'

// The current project, at the top of the sidebar. It is always shown, with
// one project too: projects are where tasks live, not an account setting.
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { projects, current, currentId, select } = useCurrentProject()

const tooltip = computed(() => t('projects.current_tooltip', { name: current.value?.name ?? '' }))
const currentInitial = computed(() => current.value?.name?.trim().charAt(0).toUpperCase() ?? '')

const choose = (value: unknown) => {
    if (typeof value !== 'string' || value === currentId.value) return
    select(value)
    // A task's own page belongs to its project; go back to the list.
    if (route.path.startsWith('/tasks/') && route.path !== '/tasks/new') void router.push('/tasks')
}

const creating = ref(false)
const newName = ref('')
const { create } = useProjectMutations()
const canCreate = computed(() => newName.value.trim() !== '' && !create.isPending.value)
watch(creating, (open) => { if (open) newName.value = '' })

const createProject = async () => {
    if (!canCreate.value) return
    try {
        const created = await create.mutateAsync(newName.value.trim())
        choose(created.id)
        creating.value = false
        toast.success(t('projects.toast_created'))
    } catch (err) {
        toast.error(parseApiError(err).userMessage)
    }
}
</script>
