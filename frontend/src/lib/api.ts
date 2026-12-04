// Thin fetch wrapper for the versioned REST API. Session auth uses HttpOnly cookies; mutating requests carry the
// double-submit CSRF token read from the readable `pms_csrf` cookie. Portal requests carry X-Portal-Request.

export const API_BASE = "/api/v1";

export class ApiError extends Error {
  status: number;
  code: string;
  details?: Record<string, unknown>;
  constructor(status: number, code: string, message: string, details?: Record<string, unknown>) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
  }
  /** Field-level validation messages, if any. */
  get fieldErrors(): Record<string, string> {
    const out: Record<string, string> = {};
    if (this.details) {
      for (const [k, v] of Object.entries(this.details)) if (typeof v === "string") out[k] = v;
    }
    return out;
  }
}

export function readCookie(name: string): string | undefined {
  return document.cookie
    .split("; ")
    .find((c) => c.startsWith(name + "="))
    ?.split("=")[1];
}

type Opts = { method?: string; body?: unknown; portal?: boolean; signal?: AbortSignal; form?: FormData };

let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export async function request<T>(path: string, opts: Opts = {}): Promise<{ data: T; meta?: Record<string, number>; raw: Record<string, unknown> }> {
  const method = opts.method ?? "GET";
  const headers: Record<string, string> = { Accept: "application/json" };
  let body: BodyInit | undefined;
  if (opts.form) {
    body = opts.form;
  } else if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(opts.body);
  }
  if (method !== "GET") {
    if (opts.portal) headers["X-Portal-Request"] = "1";
    else {
      const csrf = readCookie("pms_csrf");
      if (csrf) headers["X-CSRF-Token"] = csrf;
    }
  }
  const res = await fetch(API_BASE + path, { method, headers, body, credentials: "same-origin", signal: opts.signal });
  if (res.status === 204) return { data: undefined as T, raw: {} };
  let json: Record<string, unknown> = {};
  try {
    json = await res.json();
  } catch {
    /* non-JSON */
  }
  if (!res.ok) {
    const e = (json.error ?? {}) as { code?: string; message?: string; details?: Record<string, unknown> };
    const err = new ApiError(res.status, e.code ?? "HTTP_" + res.status, e.message ?? res.statusText, e.details);
    if (res.status === 401 && !opts.portal && !path.startsWith("/auth/")) onUnauthorized?.();
    throw err;
  }
  return { data: json.data as T, meta: json.meta as Record<string, number> | undefined, raw: json };
}

export const api = {
  get: async <T,>(path: string, signal?: AbortSignal) => (await request<T>(path, { signal })).data,
  list: async <T,>(path: string) => {
    const r = await request<T[]>(path);
    return { items: r.data ?? [], meta: r.meta ?? {}, raw: r.raw };
  },
  post: async <T,>(path: string, body?: unknown) => (await request<T>(path, { method: "POST", body })).data,
  patch: async <T,>(path: string, body?: unknown) => (await request<T>(path, { method: "PATCH", body })).data,
  put: async <T,>(path: string, body?: unknown) => (await request<T>(path, { method: "PUT", body })).data,
  del: async (path: string) => {
    await request<void>(path, { method: "DELETE" });
  },
  upload: async <T,>(path: string, form: FormData) => (await request<T>(path, { method: "POST", form })).data,
};

export const portalApi = {
  get: async <T,>(path: string) => (await request<T>("/public" + path, { portal: true })).data,
  post: async <T,>(path: string, body?: unknown) => (await request<T>("/public" + path, { method: "POST", body, portal: true })).data,
};

export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) {
    const fields = Object.entries(e.fieldErrors);
    if (fields.length) return `${e.message}: ${fields.map(([k, v]) => `${k.replace(/_/g, " ")} ${v}`).join("; ")}`;
    if (e.code === "SCHEDULE_CONFLICT" && Array.isArray(e.details?.violations)) {
      return (e.details!.violations as { message: string }[]).map((v) => v.message).join(" • ");
    }
    return e.message;
  }
  return e instanceof Error ? e.message : "Something went wrong";
}
