<template>
    <SidebarProvider>
        <!-- Sidebar -->
        <Sidebar collapsible="icon" class="border-r border-hairline bg-surface-1">
            <!-- Header -->
            <SidebarHeader class="pt-3 pb-1 px-3 flex flex-row items-center group-data-[collapsible=icon]:px-2 group-data-[collapsible=icon]:justify-center">
                <NuxtLink to="/" class="flex items-center gap-2 min-w-0 overflow-hidden rounded-md px-1 py-0.5 hover:bg-surface-2/60 transition-colors">
                    <div
                        class="w-5 h-5 rounded-[5px] bg-primary text-primary-foreground flex items-center justify-center shrink-0">
                        <Video class="w-3.5 h-3.5" stroke-width="2" />
                    </div>
                    <span class="text-sm font-semibold tracking-tight text-ink truncate group-data-[collapsible=icon]:hidden">Lightyear</span>
                </NuxtLink>
            </SidebarHeader>

            <!-- Navigation content -->
            <SidebarContent class="py-2 gap-0">
                <!-- Project workspace: current project, new task, and project-scoped pages -->
                <div class="px-2 space-y-1.5">
                    <ProjectSwitcher v-if="isAuthenticated" />

                    <SidebarMenuButton as-child :is-active="route.path === '/tasks/new'" :tooltip="$t('nav.new_task')"
                        class="w-full justify-start gap-2.5 px-2.5 h-8 text-sm font-medium rounded-md border border-hairline bg-surface-2/60 hover:bg-surface-2 text-ink transition-colors cursor-pointer data-[active=true]:bg-sidebar-active data-[active=true]:text-sidebar-active-foreground data-[active=true]:border-transparent group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
                        <NuxtLink to="/tasks/new">
                            <Plus class="w-4 h-4 shrink-0 text-primary" stroke-width="2.25" />
                            <span class="group-data-[collapsible=icon]:hidden">{{ $t('nav.new_task') }}</span>
                        </NuxtLink>
                    </SidebarMenuButton>
                </div>

                <SidebarGroup class="px-0 pt-2 pb-0">
                    <SidebarGroupContent>
                        <SidebarMenu class="px-2 gap-0.5">
                            <SidebarMenuItem v-for="item in projectNavItems" :key="item.to">
                                <SidebarMenuButton as-child :is-active="isNavActive(item.to)"
                                    :tooltip="$t(item.label)">
                                    <NuxtLink :to="item.to"
                                        class="w-full justify-start gap-2.5 px-2.5 h-8 text-sm font-medium rounded-md transition-colors cursor-pointer flex items-center text-ink-muted hover:bg-surface-2 hover:text-ink data-[active=true]:bg-sidebar-active data-[active=true]:text-sidebar-active-foreground data-[active=true]:hover:bg-sidebar-active data-[active=true]:hover:text-sidebar-active-foreground">
                                        <component :is="item.icon" class="w-4 h-4 shrink-0" stroke-width="1.75" />
                                        <span class="group-data-[collapsible=icon]:hidden">{{ $t(item.label) }}</span>
                                    </NuxtLink>
                                </SidebarMenuButton>
                            </SidebarMenuItem>
                        </SidebarMenu>
                    </SidebarGroupContent>
                </SidebarGroup>

                <SidebarSeparator class="my-2.5 mx-2 bg-hairline" />

                <!-- Local browser sandbox (independent of the active project) -->
                <SidebarGroup class="p-0">
                    <SidebarGroupContent>
                        <SidebarMenu class="px-2 gap-0.5">
                            <SidebarMenuItem v-for="item in toolNavItems" :key="item.to">
                                <SidebarMenuButton as-child :is-active="isNavActive(item.to)"
                                    :tooltip="$t(item.label)">
                                    <NuxtLink :to="item.to"
                                        class="w-full justify-start gap-2.5 px-2.5 h-8 text-sm font-medium rounded-md transition-colors cursor-pointer flex items-center text-ink-muted hover:bg-surface-2 hover:text-ink data-[active=true]:bg-sidebar-active data-[active=true]:text-sidebar-active-foreground data-[active=true]:hover:bg-sidebar-active data-[active=true]:hover:text-sidebar-active-foreground">
                                        <component :is="item.icon" class="w-4 h-4 shrink-0" stroke-width="1.75" />
                                        <span class="group-data-[collapsible=icon]:hidden">{{ $t(item.label) }}</span>
                                    </NuxtLink>
                                </SidebarMenuButton>
                            </SidebarMenuItem>
                        </SidebarMenu>
                    </SidebarGroupContent>
                </SidebarGroup>
            </SidebarContent>

            <!-- Footer: Settings, switchers, Profile -->
            <SidebarFooter class="border-t border-hairline p-2 gap-1">
                <!-- Switchers -->
                <div class="flex items-center gap-1 group-data-[collapsible=icon]:hidden">
                    <div class="flex-1 min-w-0">
                        <LanguageSwitcher />
                    </div>
                    <ThemeSwitcher />
                </div>

                <!-- Documentation -->
                <SidebarMenu class="gap-1">
                    <SidebarMenuItem>
                        <SidebarMenuButton as-child :tooltip="$t('common.documentation')">
                            <a href="#"
                                class="w-full justify-start gap-2.5 px-2.5 h-8 text-sm font-medium text-ink-muted hover:bg-surface-2 hover:text-ink rounded-md transition-colors cursor-pointer flex items-center">
                                <BookOpen class="w-4 h-4 shrink-0" stroke-width="1.75" />
                                <span class="group-data-[collapsible=icon]:hidden">{{ $t('common.documentation')
                                }}</span>
                            </a>
                        </SidebarMenuButton>
                    </SidebarMenuItem>
                </SidebarMenu>

                <!-- Auth/User profile -->
                <SidebarMenu v-if="isAuthenticated">
                    <SidebarMenuItem>
                        <DropdownMenu>
                            <DropdownMenuTrigger as-child>
                                <SidebarMenuButton
                                    size="lg"
                                    class="w-full flex items-center gap-2.5 px-3 h-12 rounded-lg hover:bg-surface-2 transition-all cursor-pointer border border-transparent hover:border-hairline data-[state=open]:bg-surface-2 group-data-[collapsible=icon]:!p-0 group-data-[collapsible=icon]:!h-9 group-data-[collapsible=icon]:!w-9 group-data-[collapsible=icon]:justify-center"
                                    :tooltip="user?.username"
                                >
                                    <div
                                        class="w-7 h-7 rounded-full bg-surface-2 flex items-center justify-center text-xs font-bold text-ink-subtle shrink-0 border border-hairline overflow-hidden shadow-sm"
                                    >
                                        {{ user?.username?.charAt(0)?.toUpperCase() }}
                                    </div>
                                    <div class="flex flex-col text-left min-w-0 flex-1 group-data-[collapsible=icon]:hidden leading-tight">
                                        <span class="text-xs font-semibold text-ink truncate">{{ user?.username }}</span>
                                        <span class="text-[11px] text-ink-subtle font-medium truncate mt-0.5">{{ user?.email || $t('sidebar.pro_plan') }}</span>
                                    </div>
                                    <ChevronsUpDown class="w-4 h-4 shrink-0 text-ink-subtle group-data-[collapsible=icon]:hidden ml-auto" />
                                </SidebarMenuButton>
                            </DropdownMenuTrigger>
                            <DropdownMenuContent
                                side="top"
                                align="start"
                                class="w-56 rounded-lg shadow-md border-hairline bg-surface-1 p-1"
                                :side-offset="8"
                            >
                                <DropdownMenuLabel class="p-2 font-normal">
                                    <div class="flex items-center gap-2.5 text-left">
                                        <div
                                            class="w-8 h-8 rounded-full bg-surface-2 flex items-center justify-center text-xs font-bold text-ink-subtle shrink-0 border border-hairline overflow-hidden shadow-sm"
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
                                <DropdownMenuItem
                                    @click="logout"
                                    class="flex items-center gap-2 px-2.5 py-1.5 text-xs text-red-500 dark:text-red-400 hover:bg-red-500/10 focus:bg-red-500/10 focus:text-red-500 rounded-md cursor-pointer font-medium transition-colors"
                                >
                                    <LogOut class="w-3.5 h-3.5 shrink-0" />
                                    <span>{{ $t('nav.logout') }}</span>
                                </DropdownMenuItem>
                            </DropdownMenuContent>
                        </DropdownMenu>
                    </SidebarMenuItem>
                </SidebarMenu>
                <SidebarMenu v-else>
                    <SidebarMenuItem>
                        <SidebarMenuButton as-child :tooltip="$t('common.login')">
                            <Button @click="showAuthModal = true" variant="outline"
                                class="w-full h-8 mt-1 font-medium text-sm shadow-xs hover:bg-surface-2 rounded-md border-hairline-strong cursor-pointer group-data-[collapsible=icon]:h-8 group-data-[collapsible=icon]:w-8 group-data-[collapsible=icon]:p-0">
                                <span class="group-data-[collapsible=icon]:hidden">{{ $t('common.login') }}</span>
                                <LogIn class="w-4 h-4 hidden group-data-[collapsible=icon]:block shrink-0" />
                            </Button>
                        </SidebarMenuButton>
                    </SidebarMenuItem>
                </SidebarMenu>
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
                <!-- Pages teleport their toolbar actions here. -->
                <div id="header-actions" class="flex items-center gap-2 shrink-0" />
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
    LogIn,
    ChevronsUpDown,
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
