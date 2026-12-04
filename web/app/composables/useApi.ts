import type { ApiResponse } from "~/lib/types/api";
import { API_ERROR_CODES, isApiErrorCode, type ApiErrorCode } from "~/lib/types/error-codes";
import { useAuth } from "./useAuth";

/**
 * Typed API composable.
 *
 * Creates a `$fetch` instance pre-configured with the API base URL and
 * automatic 401 handling. All backend endpoints return an `ApiResponse<T>`
 * envelope, so consumers should type the generic as:
 *
 *   api<ApiResponse<MyData>>('/endpoint')
 */
export interface ApiError {
    userMessage: string;
    status: number;
    /** The envelope's error.* code (see lib/types/error-codes.ts), or error.unknown. */
    code: string;
    raw: unknown;
}

/** The code a bare HTTP status stands for, when the response had no envelope. */
const statusCode = (status: number): ApiErrorCode | undefined => {
    switch (status) {
        case 401: return 'error.auth.unauthorized';
        case 403: return 'error.auth.forbidden';
        case 404: return 'error.route.not_found';
        case 405: return 'error.route.method_not_allowed';
        case 413: return 'error.body.too_large';
        case 429: return 'error.rate_limit.exceeded';
        case 500: return 'error.internal';
    }
    return undefined;
};

/**
 * Parses an error from FetchError or generic Error into a structured ApiError.
 * Logs details to console.error but keeps the userMessage clean of system/DB level details.
 */
export const parseApiError = (err: unknown): ApiError => {
    let userMessage = 'An unexpected error occurred';
    let status = 0;
    let code = 'error.unknown';

    if (!err || typeof err !== 'object') {
        return { userMessage, status, code, raw: err };
    }

    const fetchErr = err as Record<string, any>;
    status = fetchErr.statusCode || fetchErr.status || 0;

    const data = fetchErr.data as Record<string, any> | undefined;
    if (data && typeof data === 'object') {
        if (data.code) {
            code = String(data.code);
        }
        if (data.message) {
            userMessage = String(data.message);
        }
        
        // Log detailed/machine-readable details to console.error
        if (data.details) {
            console.error('[API Error Details]', {
                code,
                message: data.message,
                details: data.details,
            });
        }
    } else {
        console.error('[API Error Raw]', err);
    }

    // Quota errors are expected in normal use, so they get a translated
    // message instead of the backend's English one.
    if (code === 'error.quota.exceeded') {
        const key = data?.details?.quota === 'storage'
            ? 'usage.quota_storage_exceeded'
            : 'usage.quota_monthly_exceeded';
        const i18n = tryUseNuxtApp()?.$i18n as { t: (key: string) => string } | undefined;
        if (i18n) {
            userMessage = i18n.t(key);
        }
    }

    // A project that cannot be deleted says why; the reason picks the text.
    if (code === 'error.project.conflict') {
        const reason = String(data?.details?.reason ?? '');
        const i18n = tryUseNuxtApp()?.$i18n as { t: (key: string) => string } | undefined;
        if (i18n && ['default', 'has_tasks', 'used_by_api_key'].includes(reason)) {
            userMessage = i18n.t(`projects.delete_blocked_${reason}`);
        }
    }

    // Every envelope carries a message. Without one (a proxy's error page,
    // a dropped connection) the code, or else the status, picks the default
    // message of the generated table.
    if (!data || !data.message) {
        const fallback = isApiErrorCode(code) ? code : statusCode(status);
        if (fallback) {
            code = fallback;
            userMessage = API_ERROR_CODES[fallback].message;
        } else if (status >= 502 && status <= 504) {
            userMessage = 'The server is temporarily unreachable. Please check your connection.';
        } else if (fetchErr.message) {
            // Clean up FetchError message formatting prefix if present
            let cleanMsg = String(fetchErr.message);
            if (cleanMsg.startsWith('[') && cleanMsg.includes(']')) {
                const colonIdx = cleanMsg.lastIndexOf(':');
                if (colonIdx !== -1 && colonIdx < cleanMsg.length - 1) {
                    cleanMsg = cleanMsg.substring(colonIdx + 1).trim();
                }
            }
            userMessage = cleanMsg || 'An unexpected error occurred';
        }
    }

    return {
        userMessage,
        status,
        code,
        raw: err,
    };
};

export const useApi = () => {
    const { logout, showAuthModal } = useAuth();
    // During server rendering (TanStack Query prefetches) the browser's
    // cookie is forwarded so the API sees the same session.
    const headers = import.meta.server ? useRequestHeaders(["cookie"]) : undefined;

    // Authenticated by the HttpOnly session cookie, which the browser sends
    // on these same-origin requests.
    const apiFetch = $fetch.create({
        baseURL: "/api",
        headers,
        async onResponseError({ response }) {
            if (import.meta.client && response.status === 401) {
                logout();
                showAuthModal.value = true;
            }
        },
    });

    return apiFetch;
};

/** The HTTP status of a failed API call, or 0 when there was no response. */
export const apiErrorStatus = (err: unknown): number => {
    if (!err || typeof err !== "object") return 0;
    const e = err as { statusCode?: number; status?: number };
    return e.statusCode || e.status || 0;
};
