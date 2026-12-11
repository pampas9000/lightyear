import { useProjects } from "~/composables/queries/projects";
import type { Project } from "~/lib/types/project";

/** The cookie that remembers the current project, read on the server too. */
export const PROJECT_COOKIE = "project";
const PROJECT_COOKIE_MAX_AGE = 60 * 60 * 24 * 365;

/**
 * The project the console is working in: the sidebar switches it, and the
 * task list, new task and overview are scoped to it. It is kept in a cookie
 * so the server renders the same project the browser shows. A cookie naming
 * a project that is gone, or another user's, falls back to the default
 * project. The layout loads the projects before a page renders on the
 * server, so the current project is known during server rendering.
 */
export const useCurrentProject = () => {
    const cookie = useCookie<string | null>(PROJECT_COOKIE, {
        maxAge: PROJECT_COOKIE_MAX_AGE,
        sameSite: "lax",
        path: "/",
    });
    // Shared by every caller; the cookie is only where it is kept.
    const chosen = useState<string | null>("current_project", () => cookie.value ?? null);

    const projectsQuery = useProjects();
    const projects = computed<Project[]>(() => projectsQuery.data.value ?? []);
    const current = computed<Project | undefined>(
        () => projects.value.find((p) => p.id === chosen.value) ?? projects.value.find((p) => p.is_default),
    );
    const currentId = computed(() => current.value?.id);

    const select = (id: string) => {
        chosen.value = id;
        cookie.value = id;
    };

    return { projectsQuery, projects, current, currentId, select };
};
