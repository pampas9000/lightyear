import type { ListData } from "./api";
import type { ApiKey } from "./api-key";
import type { ImageOptions } from './image-options';

export const enum TaskStatus {
    PENDING = "PENDING",
    PROCESSING = "PROCESSING",
    COMPLETED = "COMPLETED",
    FAILED = "FAILED",
    CANCELLED = "CANCELLED",
    PARTIALLY_FAILED = "PARTIALLY_FAILED",
}

/** A job's status; a job is never PARTIALLY_FAILED. */
export const enum JobStatus {
    PENDING = "PENDING",
    PROCESSING = "PROCESSING",
    COMPLETED = "COMPLETED",
    FAILED = "FAILED",
    CANCELLED = "CANCELLED",
}

export interface Base {
    id: string;
    created_at: string;
    updated_at: string;
}

export interface File extends Base {
    name: string;
    path: string;
    size: number;
    mime_type: string;
    /** UPLOADED while stored; EXPIRED / DELETED once retention or the owner removed it. */
    status: string;
    owner_id: string;
    /** When retention removes the file; set by the lifecycle sweep. */
    expires_at?: string;
    upload_id?: string;
    upload_expires_at?: string;
    uploaded_at?: string;
    /** SHA-256 of the content, hex. */
    hash?: string;
    /** Where a source given as a URL was fetched from. */
    source_url?: string;
    width: number;
    height: number;
}

export interface CompressionTarget {
    max_bytes?: number;
}

export interface CompressionAchieved {
    bytes?: number;
}

export interface CompressionStats {
    source_bytes: number;
    output_bytes: number;
    ratio: number;
    saved_ratio: number;
    larger_than_source: boolean;
}

export interface Job extends Base {
    status: JobStatus;
    operation: string;
    /** Position of the job's source in the request's items: the jobs of one item form one row. */
    item_index: number;
    output_index?: number;
    output_name?: string;
    options: ImageOptions;
    target?: CompressionTarget;
    resolved_options?: ImageOptions;
    target_met?: boolean;
    achieved?: CompressionAchieved;
    compression?: CompressionStats;
    progress: number;
    attempts: number;
    max_attempts: number;
    error_message?: string;
    error_code?: string;
    owner_id: string;
    task_id: string;
    workflow_id?: string;
    source_file_id: string;
    source_file?: File;
    output_file_id?: string;
    output_file?: File;
}

/** The entry point a task was submitted through. */
export type TaskSource = "web" | "api" | "mcp";

export interface Task extends Base {
    status: TaskStatus;
    owner_id: string;
    project_id: string;
    source: TaskSource;
    /** The API key an api or mcp task was submitted with. */
    api_key_id?: string;
    api_key?: ApiKey;
    jobs?: Job[];
    workflow_id?: string;
}

export interface WorkflowOutput {
    name?: string;
    options: ImageOptions;
    target?: CompressionTarget;
}

export interface Workflow extends Base {
    name: string;
    outputs: WorkflowOutput[];
    owner_id: string;
}

export interface TaskStats {
    PENDING: number;
    PROCESSING: number;
    COMPLETED: number;
    FAILED: number;
    PARTIALLY_FAILED?: number;
    storage_used?: number;
    /** The storage quota in bytes; null when storage is unlimited. */
    storage_limit?: number | null;
    active_workers?: number;
    daily_chart?: number[];
    growth_rate?: number;
}

export type ListTasksData = ListData<Task>;
