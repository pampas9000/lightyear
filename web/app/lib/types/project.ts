/**
 * Projects group the tasks of one user.
 * Mirrors: server/internal/models.Project and server/internal/api/handlers/project.go
 */
import type { ListData } from "./api";

export interface Project {
    id: string;
    name: string;
    /** The project tasks go to when neither the request nor the API key names one. It cannot be deleted. */
    is_default: boolean;
    created_at: string;
    updated_at: string;
}

export type ListProjectsData = ListData<Project>;

/** Why a project could not be deleted: details.reason of error.project.conflict. */
export type ProjectConflictReason = "default" | "has_tasks" | "used_by_api_key";
