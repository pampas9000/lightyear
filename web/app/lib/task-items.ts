import type { Job, Task } from "~/lib/types/task";

/** One entry of a task's request: a source and the jobs that convert it. */
export interface TaskItem {
    /** Position in the request's items. */
    index: number;
    /** The source file's name, or its URL before it is fetched. */
    name: string;
    /** Set when the source was given as a URL. */
    url?: string;
    jobs: Job[];
}

/** Items of this many or fewer start expanded in the task list. */
export const ITEMS_EXPANDED_UP_TO = 10;

/**
 * Groups a task's jobs by item_index, in request order. Grouping by source
 * file would merge a file listed twice; the item index keeps them apart.
 */
export const groupItems = (jobs: Job[]): TaskItem[] => {
    const byIndex = new Map<number, TaskItem>();
    for (const job of jobs) {
        const index = job.item_index ?? 0;
        let item = byIndex.get(index);
        if (!item) {
            const url = job.source_file?.source_url || undefined;
            item = { index, name: job.source_file?.name || url || job.source_file_id, url, jobs: [] };
            byIndex.set(index, item);
        }
        item.jobs.push(job);
    }
    return [...byIndex.values()].sort((a, b) => a.index - b.index);
};

/** How many items a task has. */
export const itemCount = (task: Task): number => new Set(task.jobs?.map((j) => j.item_index ?? 0)).size;
