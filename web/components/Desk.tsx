"use client";

import { FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  downloadResult,
  getJob,
  isTerminal,
  Job,
  listJobs,
  submitJob,
} from "@/lib/api";

const STORES = [
  { id: "store-a", token: "demo-store-a", label: "نیکا هوم" },
  { id: "store-b", token: "demo-store-b", label: "اطلس ابزار" },
] as const;

const KINDS = [
  {
    id: "sales_report",
    label: "Sales",
    hint: "Paid orders only",
  },
  {
    id: "orders_report",
    label: "Orders",
    hint: "Every order in the range",
  },
] as const;

const STEPS = ["queued", "running", "succeeded"] as const;

function statusLabel(status: Job["status"] | "submitting"): string {
  switch (status) {
    case "submitting":
      return "Submitting";
    case "queued":
      return "Queued";
    case "running":
      return "Running";
    case "retry_wait":
      return "Retrying";
    case "succeeded":
      return "Ready";
    case "failed":
      return "Failed";
  }
}

function kindLabel(kind: Job["kind"]): string {
  return kind === "sales_report" ? "Sales" : "Orders";
}

function shortId(id: string): string {
  return id.slice(0, 8);
}

function whenLabel(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  return new Intl.DateTimeFormat("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(date);
}

function stepIndex(status: Job["status"]): number {
  if (status === "queued") return 0;
  if (status === "running" || status === "retry_wait") return 1;
  if (status === "succeeded") return 2;
  return -1;
}

export function Desk() {
  const [storeId, setStoreId] = useState<(typeof STORES)[number]["id"]>("store-a");
  const token = useMemo(
    () => STORES.find((store) => store.id === storeId)?.token ?? "demo-store-a",
    [storeId],
  );
  const storeLabel = STORES.find((store) => store.id === storeId)?.label ?? "نیکا هوم";

  const [kind, setKind] = useState<(typeof KINDS)[number]["id"]>("sales_report");
  const [start, setStart] = useState("1404-10-01");
  const [end, setEnd] = useState("1404-10-08");
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<string | null>(null);
  const [listLoading, setListLoading] = useState(true);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [downloadingId, setDownloadingId] = useState<string | null>(null);
  const [live, setLive] = useState<string>("");

  const idem = useRef<{ action: string; key: string } | null>(null);
  const pane = useRef<HTMLElement | null>(null);
  const selectedRow = useRef<HTMLButtonElement | null>(null);
  const listRequest = useRef(0);

  const action = `${kind}|${start}|${end}`;
  const refresh = useCallback(
    async (pageCursor: string | null) => {
      const requestId = ++listRequest.current;
      try {
        const page = await listJobs(token, pageCursor);
        if (requestId !== listRequest.current) return;
        setJobs(page.jobs);
        setNextCursor(page.next_cursor);
        setListError(null);
      } catch (err) {
        if (requestId !== listRequest.current) return;
        setListError(err instanceof Error ? err.message : "Could not load reports. Check that the API is running.");
      } finally {
        if (requestId === listRequest.current) setListLoading(false);
      }
    },
    [token],
  );

  useEffect(() => {
    const saved = window.sessionStorage.getItem("jobrelay-store");
    if (saved === "store-a" || saved === "store-b") setStoreId(saved);
  }, []);

  useEffect(() => {
    window.sessionStorage.setItem("jobrelay-store", storeId);
    setSelectedId(null);
    setCursor(null);
    setFormError(null);
    setLive("");
    setJobs([]);
    setNextCursor(null);
    setListLoading(true);
    void refresh(null);
  }, [refresh, storeId]);

  useEffect(() => {
    const open = jobs.some((job) => !isTerminal(job.status));
    if (!open && !selectedId) return;
    const timer = window.setInterval(() => {
      void refresh(cursor);
      if (selectedId) {
        void getJob(token, selectedId)
          .then((job) => {
            setJobs((current) =>
              current.map((item) => (item.job_id === job.job_id ? job : item)),
            );
            if (isTerminal(job.status)) {
              setLive((current) =>
                current === "CSV downloaded"
                  ? current
                  : job.status === "succeeded"
                    ? "Report ready to download"
                    : job.last_error_message || "Report failed",
              );
            }
          })
          .catch(() => undefined);
      }
    }, 1000);
    return () => window.clearInterval(timer);
  }, [jobs, selectedId, token, refresh, cursor]);

  useEffect(() => {
    const node = pane.current;
    if (!node) return;
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)");
    if (reduce.matches) return;
    const onMove = (event: PointerEvent) => {
      const box = node.getBoundingClientRect();
      node.style.setProperty("--mx", `${event.clientX - box.left}px`);
      node.style.setProperty("--my", `${event.clientY - box.top}px`);
    };
    node.addEventListener("pointermove", onMove);
    return () => node.removeEventListener("pointermove", onMove);
  }, []);

  useEffect(() => {
    selectedRow.current?.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }, [selectedId]);

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setFormError(null);
    if (!idem.current || idem.current.action !== action) {
      idem.current = { action, key: crypto.randomUUID() };
    }
    setSubmitting(true);
    setLive("Submitting report");
    try {
      const accepted = await submitJob(token, idem.current.key, { kind, start, end });
      idem.current = null;
      setSelectedId(accepted.job_id);
      setCursor(null);
      await refresh(null);
      setLive("Report queued");
    } catch (err) {
      const message = err instanceof Error ? err.message : "Could not submit the report";
      setFormError(`${message} Fix the dates or try again.`);
      setLive("Submit failed");
    } finally {
      setSubmitting(false);
    }
  }

  async function onDownload(job: Job) {
    setDownloadingId(job.job_id);
    setListError(null);
    try {
      const blob = await downloadResult(token, job.job_id);
      const href = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = href;
      link.download = `${job.kind}-${job.start}-${job.end}.csv`;
      link.click();
      URL.revokeObjectURL(href);
      setLive("CSV downloaded");
    } catch (err) {
      setListError(err instanceof Error ? err.message : "Could not download the CSV. Try again.");
    } finally {
      setDownloadingId(null);
    }
  }

  function reuseJob(job: Job) {
    setKind(job.kind);
    setStart(job.start);
    setEnd(job.end);
    setFormError(null);
    setLive("Form filled from that report. Request it again when ready.");
  }

  const selected = jobs.find((job) => job.job_id === selectedId) ?? null;
  const openCount = jobs.filter((job) => !isTerminal(job.status)).length;

  return (
    <div className="scene">
      <div className="light light-a" aria-hidden="true" />
      <div className="light light-b" aria-hidden="true" />

      <header className="bar glass">
        <p className="mark">JobRelay</p>
        <div className="stores" role="group" aria-label="Store">
          {STORES.map((store) => (
            <button
              key={store.id}
              type="button"
              className={store.id === storeId ? "chip on" : "chip"}
              aria-pressed={store.id === storeId}
              onClick={() => setStoreId(store.id)}
            >
              {store.label}
            </button>
          ))}
        </div>
      </header>

      <main className="desk">
        <section className="pane glass" ref={pane}>
          <h1>Request a report</h1>
          <p className="lede">
            Working as {storeLabel}. Dates are Jalali. The until day is not included.
          </p>

          <form onSubmit={onSubmit}>
            <fieldset>
              <legend>Report</legend>
              <div className="kinds">
                {KINDS.map((item) => (
                  <label key={item.id} className={kind === item.id ? "choice on" : "choice"}>
                    <input
                      type="radio"
                      name="kind"
                      value={item.id}
                      checked={kind === item.id}
                      onChange={() => setKind(item.id)}
                    />
                    <span>
                      {item.label}
                      <small>{item.hint}</small>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>

            <div className="dates">
              <label>
                From
                <input
                  value={start}
                  onChange={(event) => setStart(event.target.value)}
                  inputMode="numeric"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="1404-10-01"
                  aria-describedby="date-help"
                  required
                />
              </label>
              <label>
                Until
                <input
                  value={end}
                  onChange={(event) => setEnd(event.target.value)}
                  inputMode="numeric"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="1404-10-02"
                  aria-describedby="date-help"
                  required
                />
              </label>
            </div>
            <p className="hint" id="date-help">
              Use YYYY-MM-DD. From {start || "…"} up to, but not including, {end || "…"}.
            </p>

            {formError ? (
              <p className="error" role="alert">
                {formError}
              </p>
            ) : null}

            <button className="primary" type="submit" disabled={submitting}>
              {submitting ? "Submitting" : "Request report"}
            </button>
          </form>
        </section>

        <section className="list glass" aria-labelledby="reports-heading">
          <div className="list-head">
            <h2 id="reports-heading">Reports</h2>
            <p className="store-note">
              {openCount > 0 ? `${storeLabel}, ${openCount} in progress` : storeLabel}
            </p>
          </div>

          {selected ? (
            <div className="focus" aria-live="polite">
              <p className="focus-title">
                {kindLabel(selected.kind)}, {selected.start} to {selected.end}
              </p>
              <ol className="trail">
                {STEPS.map((step, index) => {
                  const current = stepIndex(selected.status);
                  const failed = selected.status === "failed";
                  const state =
                    failed && index === Math.max(current, 1)
                      ? "failed"
                      : current > index
                        ? "done"
                        : current === index
                          ? "now"
                          : "wait";
                  return (
                    <li key={step} className={state}>
                      {step === "succeeded" ? "Ready" : statusLabel(step)}
                    </li>
                  );
                })}
              </ol>
              {selected.status === "retry_wait" ? (
                <p className="hint">The worker will try this report again.</p>
              ) : null}
              {selected.status === "succeeded" ? (
                <button
                  type="button"
                  className="download"
                  disabled={downloadingId === selected.job_id}
                  onClick={() => void onDownload(selected)}
                >
                  {downloadingId === selected.job_id ? "Downloading" : "Download CSV"}
                </button>
              ) : null}
              {selected.status === "failed" ? (
                <div className="fail-box">
                  <p className="error">
                    {selected.last_error_message || "This report failed."}
                  </p>
                  <button type="button" className="ghost" onClick={() => reuseJob(selected)}>
                    Use these dates again
                  </button>
                </div>
              ) : null}
            </div>
          ) : (
            <p className="hint">Select a report to watch its progress and download the CSV.</p>
          )}

          {listError ? (
            <p className="error" role="alert">
              {listError}{" "}
              <button type="button" className="text-btn" onClick={() => void refresh(cursor)}>
                Try again
              </button>
            </p>
          ) : null}

          {listLoading ? <p className="empty">Loading reports…</p> : null}

          {!listLoading && jobs.length === 0 && !listError ? (
            <p className="empty">No reports for {storeLabel} yet. Request one with the form.</p>
          ) : null}

          {!listLoading && jobs.length > 0 ? (
            <ul>
              {jobs.map((job) => {
                const active = job.job_id === selectedId;
                return (
                  <li key={job.job_id}>
                    <button
                      type="button"
                      ref={active ? selectedRow : undefined}
                      className={active ? "row on" : "row"}
                      aria-pressed={active}
                      onClick={() => setSelectedId(job.job_id)}
                    >
                      <span className="row-main">
                        <span className="row-kind">{kindLabel(job.kind)}</span>
                        <span className="row-range">
                          {job.start} to {job.end}
                        </span>
                        <span className="row-meta">
                          {whenLabel(job.created_at)}  {shortId(job.job_id)}
                        </span>
                      </span>
                      <span className={`pill ${job.status}`}>{statusLabel(job.status)}</span>
                    </button>
                    {job.status === "succeeded" ? (
                      <button
                        type="button"
                        className="row-download"
                        disabled={downloadingId === job.job_id}
                        onClick={() => void onDownload(job)}
                      >
                        {downloadingId === job.job_id ? "Downloading" : "Download CSV"}
                      </button>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          ) : null}

          <div className="pager">
            <button
              type="button"
              className="ghost"
              disabled={!cursor}
              onClick={() => {
                setCursor(null);
                setListLoading(true);
                void refresh(null);
              }}
            >
              Newest
            </button>
            <button
              type="button"
              className="ghost"
              disabled={!nextCursor}
              onClick={() => {
                if (!nextCursor) return;
                setCursor(nextCursor);
                setListLoading(true);
                void refresh(nextCursor);
              }}
            >
              Older
            </button>
          </div>
        </section>
      </main>

      <p className="live" role="status" aria-live="polite">
        {submitting ? "Submitting" : live || (selected ? statusLabel(selected.status) : "")}
      </p>
    </div>
  );
}
