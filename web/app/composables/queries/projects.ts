import { useMutation, useQuery, useQueryClient } from "@tanstack/vue-query";
import { useApi } from "~/composables/useApi";
import { useAuth } from "~/composables/useAuth";
import { prefetchOnServer } from "./prefetch";
import { queryKeys } from "~/lib/query-keys";
import type { ApiResponse } from "~/lib/types/api";
import type { ListProjectsData, Project } from "~/lib/types/project";

/** The user's projects, the default one first. One page of 100 covers them all in practice. */
export const useProjects = () => {
    const api = useApi();
    const { isAuthenticated } = useAuth();
    const query = useQuery({
        queryKey: queryKeys.projects.all,
        queryFn: async () =>
            (await api<ApiResponse<ListProjectsData>>("/projects", { query: { limit: 100 } })).data.items,
        enabled: isAuthenticated,
    });
    prefetchOnServer(query, isAuthenticated);
    return query;
};

/** Create, rename and delete. Each success refetches the list. */
export const useProjectMutations = () => {
    const api = useApi();
    const queryClient = useQueryClient();
    const refresh = () => queryClient.invalidateQueries({ queryKey: queryKeys.projects.all });

    const create = useMutation({
        mutationFn: async (name: string) =>
            (await api<ApiResponse<Project>>("/projects", { method: "POST", body: { name } })).data,
        onSuccess: () => void refresh(),
    });

    const rename = useMutation({
        mutationFn: async ({ id, name }: { id: string; name: string }) =>
            (await api<ApiResponse<Project>>(`/projects/${id}`, { method: "PATCH", body: { name } })).data,
        onSuccess: () => void refresh(),
    });

    const remove = useMutation({
        mutationFn: async (id: string) => {
            await api<ApiResponse<Project>>(`/projects/${id}`, { method: "DELETE" });
        },
        onSuccess: () => void refresh(),
    });

    return { create, rename, remove };
};
