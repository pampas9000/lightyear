import { Uppy } from "@uppy/core";
import AwsS3 from "@uppy/aws-s3";
import { toast } from "vue-sonner";
import { useApi, parseApiError } from "~/composables/useApi";
import { createLimiter, probeImage, sha256File } from "~/lib/upload-prep";
import type { ApiResponse } from "~/lib/types/api";
import type { CompleteUploadData, DraftFile, InitUploadData, ListPartsData, SignPartData } from "~/lib/types/s3";
import type { SourceProbeSummary } from "@/components/ImageOptionsForm.vue";

/** A file in the new-task queue: picked locally (and uploading) or added from the drafts. */
export type QueueItem = {
    id: string; // Client ID
    source: "local" | "recent";
    uppyId?: string;
    serverFileId?: string;
    name: string;
    size: number;
    progress: number;
    status: "queued" | "uploading" | "uploaded" | "error" | "deleting" | "aborting";
    type?: string;
    error?: string;
    hash?: string;
    probe?: SourceProbeSummary;
};

/**
 * The formats compute-imageops reads, by extension: the libvips loaders it
 * leaves allowed (JPEG, PNG, WebP, GIF, TIFF, HEIF and JPEG XL).
 */
const MIME_BY_EXTENSION: Record<string, string> = {
    jpg: "image/jpeg",
    jpeg: "image/jpeg",
    jpe: "image/jpeg",
    jfif: "image/jpeg",
    png: "image/png",
    webp: "image/webp",
    gif: "image/gif",
    tif: "image/tiff",
    tiff: "image/tiff",
    heic: "image/heic",
    heif: "image/heif",
    hif: "image/heif",
    avif: "image/avif",
    jxl: "image/jxl",
};

/** HEIF major brands (the `ftyp` box) that libvips' heifload reads. */
const MIME_BY_HEIF_BRAND: Record<string, string> = {
    avif: "image/avif",
    avis: "image/avif",
    heic: "image/heic",
    heix: "image/heic",
    heim: "image/heic",
    heis: "image/heic",
    hevc: "image/heic",
    hevx: "image/heic",
    mif1: "image/heif",
    msf1: "image/heif",
};

/** The image MIME type a file header shows, or null when it is not a format we read. */
const sniffImageType = (head: Uint8Array): string | null => {
    const bytesAt = (offset: number, bytes: number[]) => bytes.every((b, i) => head[offset + i] === b);
    const textAt = (offset: number, text: string) => bytesAt(offset, [...text].map((c) => c.charCodeAt(0)));

    if (bytesAt(0, [0xff, 0xd8, 0xff])) return "image/jpeg";
    if (bytesAt(0, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) return "image/png";
    if (textAt(0, "RIFF") && textAt(8, "WEBP")) return "image/webp";
    if (textAt(0, "GIF87a") || textAt(0, "GIF89a")) return "image/gif";
    // Classic and BigTIFF, either byte order.
    if (textAt(0, "II") && (head[2] === 0x2a || head[2] === 0x2b) && head[3] === 0) return "image/tiff";
    if (textAt(0, "MM") && head[2] === 0 && (head[3] === 0x2a || head[3] === 0x2b)) return "image/tiff";
    // JPEG XL: a bare codestream or the ISOBMFF container.
    if (bytesAt(0, [0xff, 0x0a])) return "image/jxl";
    if (bytesAt(0, [0, 0, 0, 0x0c, 0x4a, 0x58, 0x4c, 0x20, 0x0d, 0x0a, 0x87, 0x0a])) return "image/jxl";
    if (textAt(4, "ftyp")) return MIME_BY_HEIF_BRAND[String.fromCharCode(...head.subarray(8, 12))] ?? null;
    return null;
};

/**
 * The MIME type to upload a file as, or null when the worker cannot read it.
 * Browsers often leave `file.type` empty for JXL and HEIC, so the extension
 * decides, and the header when the extension is missing or unknown.
 */
const detectImageType = async (file: File): Promise<string | null> => {
    const dot = file.name.lastIndexOf(".");
    const byExtension = dot >= 0 ? MIME_BY_EXTENSION[file.name.slice(dot + 1).toLowerCase()] : undefined;
    if (byExtension) return byExtension;
    return sniffImageType(new Uint8Array(await file.slice(0, 16).arrayBuffer()));
};

// Presigned URLs live an hour; re-sign a part a little before that.
const PART_URL_TTL_MS = 50 * 60 * 1000;

interface UploadQueueHooks {
    /** Called after the queue changes outside a reactive update (uploads finishing, files removed). */
    onChange: () => void;
    /** Deletes a stored file the user removed from the queue. */
    deleteServerFile: (fileId: string) => Promise<unknown>;
}

/**
 * The files of a new task and their uploads. Each file is hashed and probed,
 * then /upload/init either finds it already stored (fast upload) or signs a
 * single PUT or a multipart upload that Uppy runs. Uppy lives while the
 * calling component is mounted.
 */
export const useUploadQueue = ({ onChange, deleteServerFile }: UploadQueueHooks) => {
    const api = useApi();
    const { t } = useI18n();

    const files = ref<QueueItem[]>([]);
    const globalProgress = ref(0);
    /** Server file id by client id, for every uploaded file. */
    const uploadedFileIds = ref<Record<string, string>>({});

    const isUploading = computed(() => files.value.some((f) => f.status === "uploading" || f.status === "queued"));

    // Probe summary from the first uploaded file in current queue
    const firstFileProbe = computed<SourceProbeSummary | null>(() => {
        const item = files.value.find((f) => f.probe);
        return item?.probe || null;
    });

    let uppy: Uppy;

    // Hashing reads the whole file, so cap how many run at once.
    const prepareSlot = createLimiter(3);

    onMounted(() => {
        uppy = new Uppy({
            restrictions: {
                maxNumberOfFiles: 50,
                // Every file arrives with the type detectImageType gave it.
                allowedFileTypes: ["image/*"],
            },
            autoProceed: true,
        });

        // /upload/init has already run for every file Uppy sees: it chose single
        // PUT or multipart by size and signed the URLs, which arrive in file.meta.
        uppy.use(AwsS3, {
            shouldUseMultipart: (file) => Boolean(file.meta.uploadId),
            limit: 4,
            // Same rule as partSize in server/internal/api/handlers/upload.go.
            getChunkSize: (file) => Math.max(5 * 1024 * 1024, Math.ceil(file.size / 10000)),
            getUploadParameters: (file) => ({ method: "PUT", url: file.meta.url as string }),
            createMultipartUpload: (file) => ({
                uploadId: file.meta.uploadId as string,
                key: file.meta.key as string,
            }),
            listParts: async (file, { uploadId, key }) => {
                const res = await api<ApiResponse<ListPartsData>>(
                    `/upload/multipart/${uploadId}/list-parts?key=${encodeURIComponent(key)}`,
                );
                return res.data.parts.map((p) => ({ PartNumber: p.part_number, Size: p.size, ETag: p.etag }));
            },
            signPart: async (file, { uploadId, key, partNumber }) => {
                const cached = (file.meta.partUrls as string[] | undefined)?.[partNumber - 1];
                const signedAt = (file.meta.signedAt as number | undefined) ?? 0;
                if (cached && Temporal.Now.instant().epochMilliseconds - signedAt < PART_URL_TTL_MS) {
                    return { url: cached };
                }
                const res = await api<ApiResponse<SignPartData>>(
                    `/upload/multipart/${uploadId}/sign-part/${partNumber}?key=${encodeURIComponent(key)}`,
                );
                return { url: res.data.url };
            },
            abortMultipartUpload: async (file, { uploadId, key }) => {
                await api(`/upload/multipart/${uploadId}/abort`, {
                    method: "POST",
                    body: { key },
                });
            },
            // What this returns becomes the upload-success response body.
            completeMultipartUpload: async (file, { key, parts }) => {
                const res = await api<ApiResponse<CompleteUploadData>>("/upload/complete", {
                    method: "POST",
                    body: { key, parts: parts.map((p) => ({ part_number: p.PartNumber, etag: p.ETag })) },
                });
                return res.data;
            },
        });

        uppy.on("file-added", (file) => {
            const f = files.value.find((f) => f.id === file.meta.clientId);
            if (f) {
                f.uppyId = file.id;
                f.status = "uploading";
            }
        });

        uppy.on("file-removed", (file) => {
            files.value = files.value.filter((f) => f.uppyId !== file.id);
        });

        uppy.on("upload-progress", (file, progress) => {
            if (!file) return;
            const f = files.value.find((f) => f.uppyId === file.id);
            if (f) {
                f.status = "uploading";
                const p = progress as any;
                f.progress = Math.round((p.bytesUploaded / p.bytesTotal) * 100);
            }
        });

        uppy.on("progress", (progress) => {
            globalProgress.value = progress;
        });

        uppy.on("upload-success", async (file, response) => {
            if (!file) return;
            const f = files.value.find((f) => f.uppyId === file.id);
            try {
                // Multipart was completed inside Uppy; a single PUT still needs
                // the server to record the object.
                let fileId = (response.body as CompleteUploadData | undefined)?.file_id;
                if (!file.meta.uploadId) {
                    const res = await api<ApiResponse<CompleteUploadData>>("/upload/complete", {
                        method: "POST",
                        body: { key: file.meta.key },
                    });
                    fileId = res.data.file_id;
                }
                if (!f) return;
                f.status = "uploaded";
                f.progress = 100;
                if (fileId) {
                    uploadedFileIds.value[f.id] = fileId;
                    f.serverFileId = fileId;
                }
                onChange();
            } catch (err) {
                if (f) {
                    f.status = "error";
                    f.error = parseApiError(err).userMessage;
                }
            }
        });

        uppy.on("upload-error", (file, error) => {
            if (!file) return;
            const f = files.value.find((f) => f.uppyId === file.id);
            if (f) {
                f.status = "error";
                f.error = parseApiError(error).userMessage;
            }
        });
    });

    onUnmounted(() => {
        if (uppy) {
            const u = uppy as any;
            if (typeof u.close === "function") {
                u.close();
            } else if (typeof u.destroy === "function") {
                u.destroy();
            }
        }
    });

    const processSingleFile = async (file: File) => {
        // Refused before it is queued: /upload/init would create a record for it.
        let type: string | null;
        try {
            type = await detectImageType(file);
        } catch {
            type = null;
        }
        if (!type) {
            toast.error(t("new_task.unsupported_file_type", { name: file.name }));
            return;
        }

        // Show the file at once; hashing, probing and /upload/init follow.
        files.value.push({
            id: `local-${crypto.randomUUID()}`,
            source: "local",
            name: file.name,
            size: file.size,
            progress: 0,
            status: "queued",
            type,
        });
        const item = files.value[files.value.length - 1]!;
        const isQueued = () => files.value.includes(item);

        try {
            await prepareSlot(async () => {
                if (!isQueued()) return;
                const [hash, probe] = await Promise.all([sha256File(file), probeImage(file)]);
                item.hash = hash;
                item.probe = probe;

                // Local duplicate prevention
                if (files.value.some((f) => f !== item && f.hash === hash)) {
                    files.value = files.value.filter((f) => f !== item);
                    toast.warning(`文件 '${file.name}' 已经存在于当前列表中`);
                    return;
                }

                const { data: init } = await api<ApiResponse<InitUploadData>>("/upload/init", {
                    method: "POST",
                    body: { filename: file.name, type, size: file.size, hash },
                });
                if (!isQueued()) return;

                if (init.fast_upload) {
                    item.serverFileId = init.file_id;
                    item.status = "uploaded";
                    item.progress = 100;
                    uploadedFileIds.value[item.id] = init.file_id;
                    toast.success(`文件 '${file.name}' 秒传成功！`);
                    onChange();
                    return;
                }

                uppy.addFile({
                    name: file.name,
                    type,
                    data: file,
                    meta: {
                        clientId: item.id,
                        key: init.key,
                        url: init.url,
                        uploadId: init.upload_id,
                        partUrls: init.part_urls,
                        signedAt: Temporal.Now.instant().epochMilliseconds,
                    },
                });
            });
        } catch (err: any) {
            console.error("Failed to process file:", err);
            const errMsg = parseApiError(err).userMessage || err.message || String(err);
            item.status = "error";
            item.error = errMsg;
            toast.error(`初始化文件 '${file.name}' 上传失败: ${errMsg}`);
        }
    };

    /** Queues and uploads files the user picked or dropped. */
    const addLocalFiles = (list: FileList | File[]) => {
        Array.from(list).forEach((file) => {
            processSingleFile(file);
        });
    };

    /** Queues a stored draft file; returns false when it is already queued. */
    const addServerFile = (file: DraftFile) => {
        if (files.value.some((f) => f.serverFileId === file.id)) return false;
        files.value.push({
            id: `recent-${file.id}`,
            source: "recent",
            serverFileId: file.id,
            name: file.name,
            size: file.size,
            progress: 100,
            status: "uploaded",
            type: file.mime_type || "",
        });
        uploadedFileIds.value[`recent-${file.id}`] = file.id;
        onChange();
        return true;
    };

    /** Drops a stored file from the queue after it was deleted elsewhere. */
    const forgetServerFile = (fileId: string) => {
        const idx = files.value.findIndex((f) => f.serverFileId === fileId);
        if (idx !== -1) {
            const item = files.value[idx];
            if (item) {
                const clientId = item.id;
                files.value.splice(idx, 1);
                delete uploadedFileIds.value[clientId];
            }
        }
    };

    /** Removes a file from the queue, stopping its upload and deleting what was stored. */
    const removeFile = async (id: string) => {
        const idx = files.value.findIndex((f) => f.id === id);
        if (idx === -1) return;
        const f = files.value[idx];
        if (!f) return;

        files.value.splice(idx, 1);
        if (f.uppyId) {
            try {
                uppy.removeFile(f.uppyId);
            } catch (e) {
                console.error(e);
            }
        }
        if (f.serverFileId) {
            delete uploadedFileIds.value[f.id];
            f.status = "deleting";
            try {
                await deleteServerFile(f.serverFileId);
            } catch (err) {
                console.error("Failed to delete file on server:", err);
            }
        }
        onChange();
    };

    /** Stops every upload and empties the queue. */
    const reset = () => {
        if (uppy) {
            uppy.cancelAll();
        }
        files.value = [];
        uploadedFileIds.value = {};
    };

    return {
        files,
        uploadedFileIds,
        globalProgress,
        isUploading,
        firstFileProbe,
        addLocalFiles,
        addServerFile,
        forgetServerFile,
        removeFile,
        reset,
    };
};
