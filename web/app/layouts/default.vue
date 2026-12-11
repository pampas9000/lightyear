<template>
    <SidebarProvider>
        <!-- Sidebar -->
        <Sidebar collapsible="icon" class="border-r border-hairline bg-surface-2/60 dark:bg-surface-1">
            <!-- Header (56px, aligned flush with the top bar) -->
            <SidebarHeader class="h-14 border-b border-hairline px-3 flex flex-row items-center gap-1.5 group-data-[collapsible=icon]:px-2 group-data-[collapsible=icon]:justify-center">
                <template v-if="isAuthenticated">
                    <NuxtLink to="/" title="Lightyear"
                        class="w-7 h-7 rounded-md bg-primary text-primary-foreground flex items-center justify-center shrink-0 hover:opacity-90 transition-opacity group-data-[collapsible=icon]:hidden">
                        <Video class="w-3.5 h-3.5" stroke-width="2" />
                    </NuxtLink>
                    <span class="text-ink-tertiary/70 text-sm select-none shrink-0 group-data-[collapsible=icon]:hidden" aria-hidden="true">/</span>
                    <ProjectSwitcher />
                </template>
                <NuxtLink v-else to="/" class="flex items-center gap-2.5 min-w-0 overflow-hidden rounded-md px-1 py-0.5 hover:bg-surface-2 transition-colors">
                    <div
                        class="w-6 h-6 rounded-md bg-primary text-primary-foreground flex items-center justify-center shrink-0">
                        <Video class="w-3.5 h-3.5" stroke-width="2" />
                    </div>
                    <span class="text-sm font-semibold tracking-tight text-ink truncate group-data-[collapsible=icon]:hidden">Lightyear</span>
                </NuxtLink>
            </SidebarHeader>

            <!-- Navigation content -->
            <SidebarContent class="px-2.5 pt-3.5 pb-3 gap-0">
                <!-- Primary compose action -->
                <div>
                    <SidebarMenuButton as-child :is-active="route.path === '/tasks/new'" :tooltip="$t('nav.new_task')"
                        class="w-full h-10 bg-surface-1 hover:bg-surface-2 text-ink rounded-lg border border-hairline shadow-2xs transition-colors gap-2 px-3 font-medium text-sm cursor-pointer justify-start data-[active=true]:border-primary/40 data-[active=true]:bg-primary-soft data-[active=true]:text-primary-soft-foreground group-data-[collapsible=icon]:h-9 group-data-[collapsible=icon]:w-9 group-data-[collapsible=icon]:mx-auto group-data-[collapsible=icon]:p-0 group-data-[collapsible=icon]:justify-center">
                        <NuxtLink to="/tasks/new">
                            <Plus class="w-4 h-4 shrink-0 text-primary" stroke-width="2.25" />
                            <span class="group-data-[collapsible=icon]:hidden">{{ $t('nav.new_task') }}</span>
                        </NuxtLink>
                    </SidebarMenuButton>
                </div>

                <!-- Project-scoped pages -->
                <SidebarGroup class="px-0 pt-3.5 pb-0">
                    <SidebarGroupContent>
                        <SidebarMenu class="gap-0.5">
                            <SidebarMenuItem v-for="item in projectNavItems" :key="item.to">
                                <SidebarMenuButton as-child :is-active="isNavActive(item.to)"
                                    :tooltip="$t(item.label)">
                                    <NuxtLink :to="item.to"
                                        class="w-full justify-start gap-2.5 px-2.5 h-9 text-sm font-medium rounded-md transition-colors cursor-pointer flex items-center text-ink-muted hover:bg-surface-2/80 hover:text-ink data-[active=true]:bg-surface-3/70 data-[active=true]:text-ink dark:data-[active=true]:bg-surface-2">
                                        <component :is="item.icon" class="w-4 h-4 shrink-0" stroke-width="1.75" />
                                        <span class="group-data-[collapsible=icon]:hidden">{{ $t(item.label) }}</span>
                                    </NuxtLink>
                                </SidebarMenuButton>
                            </SidebarMenuItem>
                        </SidebarMenu>
                    </SidebarGroupContent>
                </SidebarGroup>

                <SidebarSeparator class="my-3 mx-1 bg-hairline" />

                <!-- Local browser sandbox (independent of the active project) -->
                <SidebarGroup class="p-0">
                    <SidebarGroupContent>
                        <SidebarMenu class="gap-0.5">
                            <SidebarMenuItem v-for="item in toolNavItems" :key="item.to">
                                <SidebarMenuButton as-child :is-active="isNavActive(item.to)"
                                    :tooltip="$t(item.label)">
                                    <NuxtLink :to="item.to"
                                        class="w-full justify-start gap-2.5 px-2.5 h-9 text-sm font-medium rounded-md transition-colors cursor-pointer flex items-center text-ink-muted hover:bg-surface-2/80 hover:text-ink data-[active=true]:bg-surface-3/70 data-[active=true]:text-ink dark:data-[active=true]:bg-surface-2">
                                        <component :is="item.icon" class="w-4 h-4 shrink-0" stroke-width="1.75" />
                                        <span class="group-data-[collapsible=icon]:hidden">{{ $t(item.label) }}</span>
                                    </NuxtLink>
                                </SidebarMenuButton>
                            </SidebarMenuItem>
                        </SidebarMenu>
                    </SidebarGroupContent>
                </SidebarGroup>
            </SidebarContent>

            <!-- Footer: switchers and documentation -->
            <SidebarFooter class="border-t border-hairline p-2.5 gap-1">
                <!-- Documentation -->
                <SidebarMenu class="gap-1">
                    <SidebarMenuItem>
                        <SidebarMenuButton as-child :tooltip="$t('common.documentation')">
                            <a href="#"
                                class="w-full justify-start gap-2.5 px-2.5 h-9 text-sm font-medium text-ink-muted hover:bg-surface-2 hover:text-ink rounded-lg transition-colors cursor-pointer flex items-center">
                                <BookOpen class="w-4 h-4 shrink-0" stroke-width="1.75" />
                                <span class="group-data-[collapsible=icon]:hidden">{{ $t('common.documentation') }}</span>
                            </a>
                        </SidebarMenuButton>
                    </SidebarMenuItem>
                </SidebarMenu>

                <!-- Switchers -->
                <div class="flex items-center gap-1 group-data-[collapsible=icon]:hidden">
                    <div class="flex-1 min-w-0">
                        <LanguageSwitcher />
                    </div>
                    <ThemeSwitcher />
                </div>
            </SidebarFooter>
        </Sidebar>

        <!-- Main Content -->
        <SidebarInset
            class="bg-canvas text-ink min-h-screen flex flex-col antialiased font-sans transition-colors duration-200">
            <!-- Dynamic header at the top of main content -->
            <header
                class="flex h-14 shrink-0 items-center gap-2 border-b border-hairline px-4 sm:px-6 bg-canvas z-20 sticky top-0 justify-between">
                <div class="flex items-center gap-1.5 min-w-0">
                    <SidebarTrigger class="-ml-1 text-ink-subtle hover:text-ink cursor-pointer" />
                    <Separator orientation="vertical" class="mx-1 !h-4" />
                    <template v-if="isAuthenticated && current && isProjectRoute">
                        <NuxtLink to="/overview"
                            class="inline-flex items-center gap-1.5 px-1.5 py-1 rounded-md text-sm text-ink-muted hover:text-ink hover:bg-surface-2 transition-colors min-w-0">
                            <span
                                class="w-4 h-4 rounded-[4px] bg-primary-soft text-primary-soft-foreground text-[10px] font-semibold flex items-center justify-center shrink-0">
                                {{ current.name.trim().charAt(0).toUpperCase() }}
                            </span>
                            <span class="truncate max-w-[160px]">{{ current.name }}</span>
                        </NuxtLink>
                        <span class="text-ink-tertiary text-sm select-none" aria-hidden="true">/</span>
                    </template>
                    <span class="text-sm font-medium text-ink truncate">{{ pageTitle }}</span>
                </div>
                <div class="flex items-center gap-2.5 shrink-0">
                    <!-- Pages teleport their toolbar actions here. -->
                    <div id="header-actions" class="flex items-center gap-2 shrink-0" />

                    <!-- Account menu / Sign in -->
                    <DropdownMenu v-if="isAuthenticated">
                        <DropdownMenuTrigger as-child>
                            <button
                                type="button"
                                class="w-8 h-8 rounded-full bg-surface-2 hover:bg-surface-3 border border-hairline flex items-center justify-center text-xs font-semibold text-ink transition-colors cursor-pointer outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
                                :aria-label="user?.username"
                                :title="user?.username"
                            >
                                {{ user?.username?.charAt(0)?.toUpperCase() }}
                            </button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent
                            side="bottom"
                            align="end"
                            class="w-56 rounded-lg shadow-md border-hairline bg-popover p-1"
                            :side-offset="8"
                        >
                            <DropdownMenuLabel class="p-2 font-normal">
                                <div class="flex items-center gap-2.5 text-left">
                                    <div
                                        class="w-8 h-8 rounded-full bg-surface-2 flex items-center justify-center text-xs font-semibold text-ink-subtle shrink-0 border border-hairline"
                                    >
                                        {{ user?.username?.charAt(0)?.toUpperCase() }}
                                    </div>
                                    <div class="flex flex-col min-w-0 flex-1 leading-tight">
                                        <span class="text-xs font-semibold text-ink truncate">{{ user?.username }}</span>
                                        <span class="text-[11px] text-ink-subtle font-medium truncate mt-0.5">{{ user?.email || $t('sidebar.pro_plan') }}</span>
                                    </div>
                                </div>
                            </DropdownMenuLabel>
                            <DropdownMenuSeparator class="my-1 bg-hairline" />
                            <DropdownMenuItem as-child
                                class="flex items-center gap-2 px-2.5 py-1.5 text-xs text-ink hover:bg-surface-2 focus:bg-surface-2 rounded-md cursor-pointer font-medium transition-colors">
                                <NuxtLink to="/settings/api-keys">
                                    <KeyRound class="w-3.5 h-3.5 shrink-0" />
                                    <span>{{ $t('nav.api_keys') }}</span>
                                </NuxtLink>
                            </DropdownMenuItem>
                            <DropdownMenuItem as-child
                                class="flex items-center gap-2 px-2.5 py-1.5 text-xs text-ink hover:bg-surface-2 focus:bg-surface-2 rounded-md cursor-pointer font-medium transition-colors">
                                <NuxtLink to="/settings/usage">
                                    <Gauge class="w-3.5 h-3.5 shrink-0" />
                                    <span>{{ $t('nav.usage') }}</span>
                                </NuxtLink>
                            </DropdownMenuItem>
                            <DropdownMenuSeparator class="my-1 bg-hairline" />
                            <DropdownMenuItem
                                @click="logout"
                                class="flex items-center gap-2 px-2.5 py-1.5 text-xs text-red-500 dark:text-red-400 hover:bg-red-500/10 focus:bg-red-500/10 focus:text-red-500 rounded-md cursor-pointer font-medium transition-colors"
                            >
                                <LogOut class="w-3.5 h-3.5 shrink-0" />
                                <span>{{ $t('nav.logout') }}</span>
                            </DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                    <Button v-else size="sm" variant="outline" class="h-8 px-3 text-xs font-medium cursor-pointer" @click="showAuthModal = true">
                        {{ $t('common.login') }}
                    </Button>
                </div>
            </header>

            <main class="relative flex-1 overflow-y-auto">
                <div class="w-full max-w-6xl mx-auto px-4 sm:px-6 lg:px-8 py-8">
                    <slot />
                </div>
            </main>
        </SidebarInset>
    </SidebarProvider>
</template>

<script setup lang="ts">
import { useAuth } from '~/composables/useAuth'
import { useCurrentProject } from '~/composables/useCurrentProject'
import ProjectSwitcher from '~/components/ProjectSwitcher.vue'
import {
    Plus,
    LayoutDashboard,
    ListTodo,
    Zap,
    BookOpen,
    LogOut,
    KeyRound,
    Gauge,
    Video
} from '@lucide/vue'
import { Button } from '@/components/ui/button'
import {
    DropdownMenu,
    DropdownMenuTrigger,
    DropdownMenuContent,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuItem
} from '@/components/ui/dropdown-menu'
import {
    SidebarProvider,
    Sidebar,
    SidebarHeader,
    SidebarContent,
    SidebarGroup,
    SidebarGroupContent,
    SidebarMenu,
    SidebarMenuItem,
    SidebarMenuButton,
    SidebarSeparator,
    SidebarFooter,
    SidebarInset,
    SidebarTrigger
} from '@/components/ui/sidebar'
import { Separator } from '@/components/ui/separator'

const { isAuthenticated, user, logout, showAuthModal } = useAuth()
const route = useRoute()
const { t } = useI18n()

// Pages read the current project in setup, so on the server the projects
// must be loaded before they render; the browser gets them with the page.
const { projectsQuery, current } = useCurrentProject()
if (import.meta.server && isAuthenticated.value) {
    await projectsQuery.suspense().catch(() => undefined)
}

const isProjectRoute = computed(() =>
    route.path === '/overview' || route.path === '/tasks' || route.path.startsWith('/tasks/'),
)

const projectNavItems = [
    { to: '/overview', icon: LayoutDashboard, label: 'nav.overview' },
    { to: '/tasks', icon: ListTodo, label: 'nav.tasks' },
]

const toolNavItems = [
    { to: '/', icon: Zap, label: 'nav.local_transcode' },
]

const navItems = [...projectNavItems, ...toolNavItems]

const isNavActive = (to: string) => {
    if (to === '/tasks') {
        return route.path === '/tasks' || (route.path.startsWith('/tasks/') && route.path !== '/tasks/new')
    }
    return route.path === to
}

const pageTitle = computed(() => {
    if (route.path === '/tasks/new') return t('nav.new_task')
    if (route.path === '/settings/api-keys') return t('nav.api_keys')
    if (route.path === '/projects') return t('nav.projects')
    if (route.path === '/settings/usage') return t('nav.usage')
    if (route.path.startsWith('/tasks/')) return t('nav.tasks')
    const item = navItems.find(i => i.to === route.path)
    return item ? t(item.label) : 'Lightyear'
})
</script>
