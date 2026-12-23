export type JobStatus =
  | "queued"
  | "running"
  | "retry_wait"
  | "succeeded"
  | "failed";

export type Job = {
  job_id: string;
  kind: "sales_report" | "orders_report";
  status: JobStatus;
  start: string;
  end: string;
  created_at: string;
  last_error_code: string | null;
  last_error_message: string | null;
};

export type JobList = {
  jobs: Job[];
  next_cursor: string | null;
};

export type ApiError = {
  error_code: string;
  error_message: string;
};

const API = process.env.NEXT_PUBLIC_API_URL ?? "http://127.0.0.1:8080";

async function parseError(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as ApiError;
    if (body.error_message) return body.error_message;
  } catch {
    /* keep fallback */
  }
  return `Request failed (${res.status})`;
}

export async function listJobs(token: string, cursor?: string | null): Promise<JobList> {
  const url = new URL("/v1/jobs", API);
  url.searchParams.set("limit", "12");
  if (cursor) url.searchParams.set("cursor", cursor);
  const res = await fetch(url, {
    headers: { Authorization: `Bearer ${token}` },
    cache: "no-store",
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as JobList;
}

export async function getJob(token: string, id: string): Promise<Job> {
  const res = await fetch(`${API}/v1/jobs/${id}`, {
    headers: { Authorization: `Bearer ${token}` },
    cache: "no-store",
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as Job;
}

export async function submitJob(
  token: string,
  idempotencyKey: string,
  body: { kind: string; start: string; end: string },
): Promise<{ job_id: string; status: string }> {
  const res = await fetch(`${API}/v1/jobs`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${token}`,
      "Content-Type": "application/json",
      "Idempotency-Key": idempotencyKey,
    },
    body: JSON.stringify(body),
  });
  if (!res.ok) throw new Error(await parseError(res));
  return (await res.json()) as { job_id: string; status: string };
}

export async function downloadResult(token: string, id: string): Promise<Blob> {
  const res = await fetch(`${API}/v1/jobs/${id}/result`, {
    headers: { Authorization: `Bearer ${token}` },
    cache: "no-store",
  });
  if (!res.ok) throw new Error(await parseError(res));
  return await res.blob();
}

export function isTerminal(status: JobStatus): boolean {
  return status === "succeeded" || status === "failed";
}
