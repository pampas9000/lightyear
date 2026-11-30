import { useVips } from "~/composables/useVips";
import { sanitize } from "~/lib/image-options";
import { extensionFor, type BatchImageItem } from "~/lib/sandbox";
import type { ImageOptions } from "~/lib/types/image-options";

const defaultSandboxOptions = (): ImageOptions => ({ format: "webp" });

/** The file name without its extension; a name with no extension stays whole. */
const stemOf = (name: string) => {
    const dot = name.lastIndexOf(".");
    return dot > 0 ? name.slice(0, dot) : name;
};

/** `name.ext`, or `name (2).ext` and up when an earlier entry took it (ignoring case, as most file systems do). */
const uniqueName = (taken: Set<string>, stem: string, ext: string) => {
    let name = `${stem}.${ext}`;
    for (let n = 2; taken.has(name.toLowerCase()); n++) name = `${stem} (${n}).${ext}`;
    taken.add(name.toLowerCase());
    return name;
};

// Revoking right after click() can cut a large download short.
const REVOKE_DOWNLOAD_AFTER_MS = 60_000;

const downloadUrl = (url: string, filename: string) => {
    const link = document.createElement("a");
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
};

/**
 * The browser sandbox: a queue of local images processed one at a time with
 * wasm-vips under one set of options. Option changes reprocess every image,
 * at once (debounced) when auto-apply is on, otherwise when the user runs it.
 */
export const useSandboxQueue = () => {
    const { probe, process, error: wasmError } = useVips();
    const { t } = useI18n();

    const items = ref<BatchImageItem[]>([]);
    const selectedItemId = ref<string | null>(null);
    const selectedItem = computed(() => items.value.find((i) => i.id === selectedItemId.value) || null);
    /** True while the selected image is being processed. */
    const isProcessing = computed(() => selectedItem.value?.status === "processing");

    const options = ref<ImageOptions>(defaultSandboxOptions());
    const autoApply = ref(false);
    const hasPendingChanges = ref(false);

    let processDebounceTimeout: ReturnType<typeof setTimeout> | null = null;
    let isQueueProcessing = false;

    // Each item's current run. Queuing an item again, replacing its file or
    // removing it starts a new run (or ends it), so a result that comes back
    // for an older run is dropped instead of overwriting the newer one.
    const runIds = new Map<string, number>();
    let lastRunId = 0;
    const startRun = (id: string) => runIds.set(id, ++lastRunId);

    /** The options each item's shown result was made with, as sanitized JSON. */
    const appliedOptions = new Map<string, string>();
    const currentOptionsKey = () => JSON.stringify(sanitize(options.value));
    const hasStaleResults = () => {
        const key = currentOptionsKey();
        return items.value.some((item) => appliedOptions.has(item.id) && appliedOptions.get(item.id) !== key);
    };

    const clearDebounce = () => {
        if (processDebounceTimeout) {
            clearTimeout(processDebounceTimeout);
            processDebounceTimeout = null;
        }
    };

    const revokeItemUrls = (item: BatchImageItem) => {
        if (item.originalUrl) URL.revokeObjectURL(item.originalUrl);
        if (item.processedUrl) URL.revokeObjectURL(item.processedUrl);
    };

    const revokeUrls = () => {
        items.value.forEach(revokeItemUrls);
    };

    onBeforeUnmount(() => {
        clearDebounce();
        revokeUrls();
    });

    /** Processes an item; returns false when its run went stale meanwhile and the result was dropped. */
    const processSingleItem = async (item: BatchImageItem, buffer: Uint8Array) => {
        const run = runIds.get(item.id);
        const startTime = performance.now();
        const requested = sanitize(options.value);
        const result = await process(buffer, requested);
        const duration = performance.now() - startTime;
        // No Blob URL is made for a stale result, so there is nothing to release.
        if (runIds.get(item.id) !== run) return false;

        appliedOptions.set(item.id, JSON.stringify(requested));
        if (item.processedUrl) {
            URL.revokeObjectURL(item.processedUrl);
        }
        item.processedBlob = new Blob([result.bytes as BlobPart], { type: result.mime });
        item.processedUrl = URL.createObjectURL(item.processedBlob);
        item.processedFormat = requested.format;

        const origSize = item.metadata ? item.metadata.size : item.file.size;
        item.metrics = {
            duration,
            size: result.bytes.length,
            savings: ((result.bytes.length - origSize) / origSize) * 100,
        };
        return true;
    };

    /** Processes pending items one by one until none is left. */
    const triggerQueueProcessing = async () => {
        if (isQueueProcessing) return;
        isQueueProcessing = true;

        try {
            while (true) {
                // An item still being read and probed is queued by its own load.
                const pendingItem = items.value.find(
                    (item) => item.status === "pending" && item.originalBuffer && item.metadata,
                );
                if (!pendingItem?.originalBuffer) break;

                const run = runIds.get(pendingItem.id);
                pendingItem.status = "processing";
                try {
                    if (await processSingleItem(pendingItem, pendingItem.originalBuffer)) {
                        pendingItem.status = "done";
                    }
                } catch (err: any) {
                    if (runIds.get(pendingItem.id) !== run) continue;
                    console.error(`Error processing item ${pendingItem.id}:`, err);
                    pendingItem.status = "failed";
                    pendingItem.error = err.message || String(err);
                }
            }
            hasPendingChanges.value = hasStaleResults();
        } finally {
            isQueueProcessing = false;
        }
    };

    /** Reads and probes an item, then queues it for processing. */
    const loadAndProcessItem = async (item: BatchImageItem) => {
        // Replacing the file or removing the item makes this load stale.
        const file = item.file;
        const isStale = () => item.file !== file || !items.value.includes(item);

        if (!item.originalBuffer) {
            try {
                const buffer = await file.arrayBuffer();
                if (isStale()) return;
                item.originalBuffer = new Uint8Array(buffer);
            } catch (err: any) {
                if (isStale()) return;
                console.error("Failed to read file buffer:", err);
                item.error = t("wasm_sandbox.read_file_failed", { error: err.message || String(err) });
                item.status = "failed";
                return;
            }
        }

        if (!item.metadata && item.originalBuffer) {
            try {
                const meta = await probe(item.originalBuffer);
                if (isStale()) return;
                item.metadata = { width: meta.width, height: meta.height, format: meta.format, size: file.size };
            } catch (e: any) {
                if (isStale()) return;
                console.error("wasm-vips probe failed:", e);
                item.error = t("wasm_sandbox.parse_meta_failed", { error: e.message || String(e) });
                item.status = "failed";
                return;
            }
        }

        triggerQueueProcessing();
    };

    const addFiles = (files: File[]) => {
        for (const file of files) {
            const id = crypto.randomUUID();
            const url = URL.createObjectURL(file);

            items.value.push({
                id,
                file,
                originalUrl: url,
                originalBuffer: null,
                metadata: null,
                processedUrl: "",
                processedBlob: null,
                metrics: null,
                error: "",
                status: "pending",
                customFilename: `${stemOf(file.name)}-processed`,
            });
            // The reactive copy, so the load's updates reach the view.
            const newItem = items.value[items.value.length - 1]!;
            startRun(id);
            if (!selectedItemId.value) {
                selectedItemId.value = id;
            }

            // Asynchronously load and process this item
            loadAndProcessItem(newItem);
        }
    };

    /** Swaps the selected item's source file in place and reprocesses it. */
    const replaceSelected = (file: File) => {
        const activeItem = selectedItem.value;
        if (!activeItem) return;

        revokeItemUrls(activeItem);
        startRun(activeItem.id);
        appliedOptions.delete(activeItem.id);

        activeItem.file = file;
        activeItem.originalUrl = URL.createObjectURL(file);
        activeItem.originalBuffer = null;
        activeItem.metadata = null;
        activeItem.processedUrl = "";
        activeItem.processedBlob = null;
        activeItem.metrics = null;
        activeItem.error = "";
        activeItem.status = "pending";
        activeItem.customFilename = `${stemOf(file.name)}-processed`;

        loadAndProcessItem(activeItem);
    };

    const removeItem = (id: string) => {
        const idx = items.value.findIndex((item) => item.id === id);
        if (idx === -1) return;
        const item = items.value[idx];
        if (!item) return;
        revokeItemUrls(item);
        runIds.delete(id);
        appliedOptions.delete(id);
        items.value.splice(idx, 1);

        if (selectedItemId.value === id) {
            if (items.value.length > 0) {
                const fallbackItem = items.value[Math.max(0, idx - 1)];
                if (fallbackItem) {
                    selectedItemId.value = fallbackItem.id;
                }
            } else {
                selectedItemId.value = null;
            }
        }
    };

    const selectItem = (id: string) => {
        selectedItemId.value = id;
    };

    /** Empties the queue and restores the default options. */
    const reset = () => {
        clearDebounce();
        revokeUrls();
        runIds.clear();
        appliedOptions.clear();
        items.value = [];
        selectedItemId.value = null;
        options.value = defaultSandboxOptions();
        autoApply.value = false;
        hasPendingChanges.value = false;
    };

    const reprocessAllItems = () => {
        items.value.forEach((item) => {
            // Items still loading are queued by their load, with the options current then.
            if (!item.originalBuffer || !item.metadata) return;
            startRun(item.id);
            item.status = "pending";
        });
        triggerQueueProcessing();
    };

    const debouncedProcess = () => {
        clearDebounce();
        processDebounceTimeout = setTimeout(() => {
            reprocessAllItems();
        }, 250);
    };

    const toggleAutoApply = () => {
        autoApply.value = !autoApply.value;
        if (autoApply.value && hasPendingChanges.value) {
            debouncedProcess();
            hasPendingChanges.value = false;
        }
    };

    const runManualProcess = async () => {
        reprocessAllItems();
        hasPendingChanges.value = false;
    };

    watch(
        options,
        () => {
            hasPendingChanges.value = hasStaleResults();
            if (autoApply.value) {
                debouncedProcess();
            }
        },
        { deep: true },
    );

    /** Saves the selected item's result under the given name (without extension). */
    const downloadSelected = (customFilename: string) => {
        const item = selectedItem.value;
        if (!item?.processedBlob) return;
        const ext = extensionFor(item.processedFormat || options.value.format);
        downloadUrl(item.processedUrl, `${customFilename || "processed-image"}.${ext}`);
    };

    /** Saves every finished result in one zip. */
    const downloadAll = async () => {
        const { zipSync } = await import("fflate");
        const files: Record<string, Uint8Array> = {};
        const taken = new Set<string>();

        for (const item of items.value) {
            if (item.processedBlob && item.status === "done") {
                const buffer = new Uint8Array(await item.processedBlob.arrayBuffer());
                const ext = extensionFor(item.processedFormat || options.value.format);
                files[uniqueName(taken, item.customFilename || "processed", ext)] = buffer;
            }
        }

        if (Object.keys(files).length === 0) return;

        const zipped = zipSync(files);
        const zipUrl = URL.createObjectURL(new Blob([zipped], { type: "application/zip" }));
        downloadUrl(zipUrl, "transcoded-images.zip");
        setTimeout(() => URL.revokeObjectURL(zipUrl), REVOKE_DOWNLOAD_AFTER_MS);
    };

    return {
        wasmError,
        items,
        selectedItemId,
        selectedItem,
        isProcessing,
        options,
        autoApply,
        hasPendingChanges,
        addFiles,
        replaceSelected,
        removeItem,
        selectItem,
        reset,
        toggleAutoApply,
        runManualProcess,
        downloadSelected,
        downloadAll,
    };
};
