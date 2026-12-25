"use client";

import React, { useEffect, useState } from "react";
import { Pause, Play, Plus, RefreshCw, RotateCcw, Send, Trash2 } from "lucide-react";
import { messagingApi, type JobQueue, type QueueMessage } from "@/lib/messaging-api";

interface Props {
  projectId: string;
  queues: JobQueue[];
  onRefresh: () => Promise<void>;
}

const STATUS_BADGE: Record<string, string> = {
  succeeded: "border-emerald-500/40 bg-emerald-500/10 text-emerald-300",
  queued: "border-white/20 bg-white/5 text-zinc-200",
  processing: "border-amber-500/40 bg-amber-500/10 text-amber-300",
  retrying: "border-amber-500/40 bg-amber-500/10 text-amber-300",
  dead_letter: "border-red-500/50 bg-red-600/20 text-red-300",
};

export function QueuesPanel({ projectId, queues, onRefresh }: Props) {
  const [selectedId, setSelectedId] = useState<string>("");
  const [messages, setMessages] = useState<QueueMessage[]>([]);
  const [statusFilter, setStatusFilter] = useState<string>("");
  const [notice, setNotice] = useState<string>("");
  const [error, setError] = useState<string>("");

  // Create Queue form
  const [showCreate, setShowCreate] = useState(false);
  const [qName, setQName] = useState("");
  const [qTarget, setQTarget] = useState("https://api.popdeploy.dev/healthz");
  const [qRetries, setQRetries] = useState("3");
  const [qBackoff, setQBackoff] = useState("5");

  // Enqueue Test Job form
  const [payloadText, setPayloadText] = useState('{"event":"order.created","order_id":"ord_1042"}');
  const [busy, setBusy] = useState(false);

  const selectedQueue = queues.find((q) => q.id === selectedId) || queues[0] || null;

  useEffect(() => {
    if (!selectedId && queues.length > 0) {
      setSelectedId(queues[0].id);
    }
  }, [queues, selectedId]);

  const loadMessages = async (qId: string, filter = statusFilter) => {
    if (!qId) {
      setMessages([]);
      return;
    }
    try {
      const res = await messagingApi.listMessages(projectId, qId, filter);
      setMessages(res.messages || []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to load queue messages");
    }
  };

  useEffect(() => {
    if (selectedQueue) {
      void loadMessages(selectedQueue.id, statusFilter);
    } else {
      setMessages([]);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedQueue?.id, statusFilter, projectId]);

  const handleCreateQueue = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const res = await messagingApi.createQueue(projectId, {
        name: qName,
        target_url: qTarget,
        max_retries: Number(qRetries) || 3,
        backoff_base_seconds: Number(qBackoff) || 5,
      });
      setNotice(`Created durable queue "${res.queue.name}" with HMAC signing.`);
      setQName("");
      setShowCreate(false);
      await onRefresh();
      setSelectedId(res.queue.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create queue");
    } finally {
      setBusy(false);
    }
  };

  const handleEnqueue = async () => {
    if (!selectedQueue) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const parsed = JSON.parse(payloadText);
      const res = await messagingApi.enqueueMessage(projectId, selectedQueue.id, parsed, 0);
      setNotice(`Enqueued job ${res.message.id} onto "${selectedQueue.name}".`);
      await loadMessages(selectedQueue.id);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to enqueue job");
    } finally {
      setBusy(false);
    }
  };

  const handleDispatchNow = async () => {
    if (!selectedQueue) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const res = await messagingApi.dispatchNow(projectId, selectedQueue.id);
      setNotice(`Dispatched ${res.dispatched} job(s) from "${selectedQueue.name}".`);
      await loadMessages(selectedQueue.id);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Dispatch failed");
    } finally {
      setBusy(false);
    }
  };

  const handleReplay = async (msgId: string) => {
    if (!selectedQueue) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const res = await messagingApi.replayMessage(projectId, selectedQueue.id, msgId, true);
      setNotice(`Replayed DLQ job ${msgId} → status: ${res.message.status}.`);
      await loadMessages(selectedQueue.id);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Replay failed");
    } finally {
      setBusy(false);
    }
  };

  const handleTogglePause = async (q: JobQueue) => {
    setError("");
    try {
      await messagingApi.togglePauseQueue(projectId, q.id, !q.paused);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Update failed");
    }
  };

  const handleDelete = async (q: JobQueue) => {
    setError("");
    try {
      await messagingApi.deleteQueue(projectId, q.id);
      if (selectedId === q.id) setSelectedId("");
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Delete failed");
    }
  };

  return (
    <div data-testid="queues-panel" className="space-y-4">
      {notice && (
        <div data-testid="queues-notice" className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-200">
          {notice}
        </div>
      )}
      {error && (
        <div className="rounded-lg border border-red-500/50 bg-red-600/15 px-4 py-2.5 text-sm text-red-200">
          {error}
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-base font-semibold text-white">Durable Background Queues</h2>
        <button
          type="button"
          data-testid="open-create-queue-btn"
          onClick={() => setShowCreate((v) => !v)}
          className="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-red-500"
        >
          <Plus className="h-3.5 w-3.5" /> New Queue
        </button>
      </div>

      {showCreate && (
        <form
          onSubmit={handleCreateQueue}
          data-testid="create-queue-form"
          className="grid gap-3 rounded-xl border border-red-500/30 bg-[#0b0b0e] p-4 md:grid-cols-4"
        >
          <div>
            <label className="mb-1 block text-xs text-zinc-400">Queue Name (slug)</label>
            <input
              data-testid="queue-name-input"
              required
              value={qName}
              onChange={(e) => setQName(e.target.value)}
              placeholder="orders-worker"
              className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
            />
          </div>
          <div className="md:col-span-2">
            <label className="mb-1 block text-xs text-zinc-400">Target Webhook URL (HMAC-SHA256 signed)</label>
            <input
              data-testid="queue-target-input"
              required
              value={qTarget}
              onChange={(e) => setQTarget(e.target.value)}
              className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
            />
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Max Retries</label>
              <input
                data-testid="queue-retries-input"
                type="number"
                min={1}
                max={10}
                value={qRetries}
                onChange={(e) => setQRetries(e.target.value)}
                className="w-full rounded-lg border border-white/15 bg-black px-2.5 py-2 text-sm text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Backoff (s)</label>
              <input
                type="number"
                min={1}
                max={300}
                value={qBackoff}
                onChange={(e) => setQBackoff(e.target.value)}
                className="w-full rounded-lg border border-white/15 bg-black px-2.5 py-2 text-sm text-white"
              />
            </div>
          </div>
          <div className="md:col-span-4 flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setShowCreate(false)}
              className="rounded-lg border border-white/15 px-3 py-1.5 text-xs text-zinc-300 hover:bg-white/5"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={busy}
              data-testid="submit-create-queue-btn"
              className="rounded-lg bg-red-600 px-4 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              Create Queue
            </button>
          </div>
        </form>
      )}

      <div className="grid gap-4 lg:grid-cols-12">
        {/* Queue List */}
        <div className="space-y-2 lg:col-span-4">
          {queues.length === 0 ? (
            <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-5 text-sm text-zinc-400">
              No queues yet. Create your first durable queue to replace Upstash QStash or Inngest.
            </div>
          ) : (
            queues.map((q) => {
              const active = selectedQueue?.id === q.id;
              return (
                <div
                  key={q.id}
                  data-testid={"queue-card-" + q.name}
                  onClick={() => setSelectedId(q.id)}
                  className={`cursor-pointer rounded-xl border p-3.5 transition ${
                    active ? "border-red-500 bg-red-600/10" : "border-white/10 bg-[#0b0b0e] hover:border-white/25"
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-sm font-semibold text-white">{q.name}</span>
                    <span className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold ${q.paused ? "border-amber-500/40 bg-amber-500/10 text-amber-300" : "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"}`}>
                      {q.paused ? "PAUSED" : "ACTIVE"}
                    </span>
                  </div>
                  <div className="mt-1 truncate text-xs text-zinc-400">{q.target_url}</div>
                  <div className="mt-2 flex items-center justify-between text-[11px] text-zinc-500">
                    <span>{q.max_retries} retries · {q.backoff_base_seconds}s backoff</span>
                    <div className="flex items-center gap-1.5" onClick={(e) => e.stopPropagation()}>
                      <button
                        type="button"
                        onClick={() => handleTogglePause(q)}
                        className="rounded border border-white/15 p-1 text-zinc-300 hover:bg-white/10"
                        title={q.paused ? "Resume" : "Pause"}
                      >
                        {q.paused ? <Play className="h-3 w-3" /> : <Pause className="h-3 w-3" />}
                      </button>
                      <button
                        type="button"
                        onClick={() => handleDelete(q)}
                        className="rounded border border-white/15 p-1 text-zinc-400 hover:border-red-500/50 hover:text-red-300"
                        title="Delete queue"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    </div>
                  </div>
                </div>
              );
            })
          )}
        </div>

        {/* Selected Queue Actions & DLQ Inspector */}
        <div className="space-y-4 lg:col-span-8">
          {selectedQueue ? (
            <>
              <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <div className="text-sm font-semibold text-white">Enqueue & Dispatch — <span className="font-mono text-red-400">{selectedQueue.name}</span></div>
                    <div className="text-xs text-zinc-400">HMAC Secret: <code className="text-zinc-300">{selectedQueue.signing_secret}</code></div>
                  </div>
                  <button
                    type="button"
                    disabled={busy}
                    data-testid="dispatch-queue-btn"
                    onClick={handleDispatchNow}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-red-500/50 bg-red-600/20 px-3 py-1.5 text-xs font-semibold text-red-200 hover:bg-red-600/30"
                  >
                    <RefreshCw className="h-3.5 w-3.5" /> Dispatch Now
                  </button>
                </div>
                <textarea
                  data-testid="enqueue-payload-input"
                  rows={2}
                  value={payloadText}
                  onChange={(e) => setPayloadText(e.target.value)}
                  className="w-full rounded-lg border border-white/15 bg-black p-2.5 font-mono text-xs text-zinc-200"
                />
                <div className="flex justify-end">
                  <button
                    type="button"
                    disabled={busy}
                    data-testid="enqueue-job-btn"
                    onClick={handleEnqueue}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-white px-3.5 py-1.5 text-xs font-semibold text-black hover:bg-zinc-200"
                  >
                    <Send className="h-3.5 w-3.5" /> Enqueue Test Job
                  </button>
                </div>
              </div>

              <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="text-sm font-semibold text-white">Message & Dead-Letter Queue (DLQ) Inspector</div>
                  <select
                    data-testid="dlq-status-filter"
                    value={statusFilter}
                    onChange={(e) => setStatusFilter(e.target.value)}
                    className="rounded-lg border border-white/15 bg-black px-2.5 py-1 text-xs text-zinc-200"
                  >
                    <option value="">All statuses</option>
                    <option value="dead_letter">Dead Letter (DLQ)</option>
                    <option value="queued">Queued</option>
                    <option value="retrying">Retrying</option>
                    <option value="succeeded">Succeeded</option>
                  </select>
                </div>

                {messages.length === 0 ? (
                  <div className="rounded-lg border border-white/5 bg-black/50 p-4 text-xs text-zinc-500">
                    No messages in this view yet. Enqueue a test job above.
                  </div>
                ) : (
                  <div className="space-y-2" data-testid="queue-messages-list">
                    {messages.map((m) => (
                      <div key={m.id} data-testid={"queue-msg-" + m.id} className="rounded-lg border border-white/10 bg-black/60 p-3 text-xs">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex items-center gap-2">
                            <span className="font-mono text-zinc-300">{m.id}</span>
                            <span className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold ${STATUS_BADGE[m.status] || STATUS_BADGE.queued}`}>
                              {m.status}
                            </span>
                            <span className="text-zinc-500">attempts: {m.attempts}/{m.max_retries}</span>
                            {m.last_http_status > 0 && <span className="text-zinc-500">HTTP {m.last_http_status}</span>}
                          </div>
                          {(m.status === "dead_letter" || m.status === "retrying") && (
                            <button
                              type="button"
                              disabled={busy}
                              data-testid={"replay-msg-btn-" + m.id}
                              onClick={() => handleReplay(m.id)}
                              className="inline-flex items-center gap-1 rounded-md bg-red-600 px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-red-500"
                            >
                              <RotateCcw className="h-3 w-3" /> 1-Click Replay
                            </button>
                          )}
                        </div>
                        <pre className="mt-2 overflow-x-auto rounded bg-zinc-950 p-2 font-mono text-[11px] text-zinc-300">
                          {JSON.stringify(m.payload_json)}
                        </pre>
                        {m.last_error && <div className="mt-1.5 text-red-400">Error: {m.last_error}</div>}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </>
          ) : (
            <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-6 text-sm text-zinc-400">
              Select or create a queue to enqueue jobs and inspect Dead-Letter Queue (DLQ) messages.
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
