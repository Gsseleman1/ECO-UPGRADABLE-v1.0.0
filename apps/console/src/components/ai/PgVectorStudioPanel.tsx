"use client";

import { useState } from "react";
import {
  createVectorCollection,
  deleteVectorCollection,
  searchVectorDocuments,
  upsertVectorDocument,
  type AIVectorCollection,
  type AIVectorSearchMatch,
  type VectorMetric,
} from "@/lib/ai-gateway-api";

interface Props {
  projectId: string;
  collections: AIVectorCollection[];
  demoMode: boolean;
  onRefresh: () => void;
}

export function PgVectorStudioPanel({ projectId, collections, demoMode, onRefresh }: Props) {
  const [selectedId, setSelectedId] = useState<string>(collections[0]?.id || "");
  const [newName, setNewName] = useState("");
  const [metric, setMetric] = useState<VectorMetric>("cosine");
  const [docContent, setDocContent] = useState("");
  const [docExtId, setDocExtId] = useState("");
  const [query, setQuery] = useState("semantic prompt caching latency");
  const [matches, setMatches] = useState<AIVectorSearchMatch[]>([]);
  const [pgSQL, setPgSQL] = useState("");
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const activeId = selectedId && collections.some((c) => c.id === selectedId)
    ? selectedId
    : collections[0]?.id || "";

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newName.trim()) return;
    setBusy(true);
    setNotice(null);
    try {
      const res = await createVectorCollection(
        projectId,
        { name: newName.trim(), dimensions: 64, distance_metric: metric },
        demoMode
      );
      setSelectedId(res.collection.id);
      setPgSQL(res.pgvector_sql);
      setNewName("");
      setNotice(`Created pgvector collection "${res.collection.name}".`);
      onRefresh();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Failed to create collection");
    } finally {
      setBusy(false);
    }
  };

  const handleUpsert = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeId || !docContent.trim()) return;
    setBusy(true);
    setNotice(null);
    try {
      await upsertVectorDocument(
        projectId,
        activeId,
        { external_id: docExtId.trim() || undefined, content: docContent.trim(), metadata: { source: "studio" } },
        demoMode
      );
      setDocContent("");
      setDocExtId("");
      setNotice("Embedded & upserted document into pgvector collection.");
      onRefresh();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Failed to upsert document");
    } finally {
      setBusy(false);
    }
  };

  const handleSearch = async () => {
    if (!activeId || !query.trim()) return;
    setBusy(true);
    setNotice(null);
    try {
      const res = await searchVectorDocuments(projectId, activeId, query.trim(), 5, demoMode);
      setMatches(res.matches);
      setPgSQL(res.pgvector_sql);
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Vector search failed");
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async (id: string) => {
    setBusy(true);
    try {
      await deleteVectorCollection(projectId, id, demoMode);
      if (selectedId === id) setSelectedId("");
      setMatches([]);
      onRefresh();
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-5" data-testid="pgvector-studio-panel">
      {notice && (
        <div data-testid="pgvector-notice" className="rounded-lg border border-red-500/40 bg-red-950/30 px-3 py-2 text-xs text-red-200">
          {notice}
        </div>
      )}

      <div className="grid gap-5 lg:grid-cols-3">
        {/* Collections list + create */}
        <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4 space-y-4">
          <h3 className="text-sm font-semibold text-white">pgvector Collections</h3>
          <form onSubmit={handleCreate} className="space-y-2">
            <input
              data-testid="pgvector-collection-name"
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              placeholder="e.g. knowledge-base"
              className="w-full rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
            />
            <div className="flex gap-2">
              <select
                value={metric}
                onChange={(e) => setMetric(e.target.value as VectorMetric)}
                className="flex-1 rounded-lg border border-zinc-800 bg-black px-2 py-1.5 text-xs text-white"
              >
                <option value="cosine">Cosine (&lt;=&gt;)</option>
                <option value="l2">L2 (&lt;-&gt;)</option>
                <option value="inner_product">Inner Product (&lt;#&gt;)</option>
              </select>
              <button
                type="submit"
                disabled={busy}
                data-testid="pgvector-create-btn"
                className="rounded-lg bg-red-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
              >
                Create
              </button>
            </div>
          </form>

          <div className="space-y-2">
            {collections.length === 0 ? (
              <p className="text-xs text-zinc-500">No vector collections yet. Create one above.</p>
            ) : (
              collections.map((c) => (
                <div
                  key={c.id}
                  onClick={() => setSelectedId(c.id)}
                  className={`cursor-pointer rounded-lg border p-2.5 text-xs transition ${
                    activeId === c.id
                      ? "border-red-500 bg-red-950/20 text-white"
                      : "border-zinc-800 bg-black text-zinc-300 hover:border-zinc-700"
                  }`}
                >
                  <div className="flex items-center justify-between">
                    <span className="font-semibold">{c.name}</span>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        handleDelete(c.id);
                      }}
                      className="text-[11px] text-zinc-500 hover:text-red-400"
                    >
                      Delete
                    </button>
                  </div>
                  <div className="mt-1 font-mono text-[10px] text-zinc-400">
                    {c.dimensions}d · {c.distance_metric} · {c.document_count} docs
                  </div>
                </div>
              ))
            )}
          </div>
        </div>

        {/* Upsert + Similarity Search */}
        <div className="lg:col-span-2 space-y-4">
          <form onSubmit={handleUpsert} className="rounded-xl border border-zinc-800 bg-zinc-950 p-4 space-y-3">
            <h3 className="text-sm font-semibold text-white">Upsert &amp; Auto-Embed Document</h3>
            <div className="grid gap-2 sm:grid-cols-3">
              <input
                value={docExtId}
                onChange={(e) => setDocExtId(e.target.value)}
                placeholder="External ID (optional)"
                className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
              />
              <input
                data-testid="pgvector-doc-content"
                value={docContent}
                onChange={(e) => setDocContent(e.target.value)}
                placeholder="Document text to embed into pgvector..."
                className="sm:col-span-2 rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
              />
            </div>
            <button
              type="submit"
              disabled={busy || !activeId}
              data-testid="pgvector-upsert-btn"
              className="rounded-lg border border-red-500/60 bg-red-600/20 px-3 py-1.5 text-xs font-semibold text-red-200 hover:bg-red-600 hover:text-white disabled:opacity-50"
            >
              Embed &amp; Upsert Document
            </button>
          </form>

          <div className="rounded-xl border border-zinc-800 bg-zinc-950 p-4 space-y-3">
            <h3 className="text-sm font-semibold text-white">Live Similarity Search</h3>
            <div className="flex gap-2">
              <input
                data-testid="pgvector-search-input"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search semantically across embedded documents..."
                className="flex-1 rounded-lg border border-zinc-800 bg-black px-3 py-2 text-xs text-white"
              />
              <button
                type="button"
                onClick={handleSearch}
                disabled={busy || !activeId}
                data-testid="pgvector-search-btn"
                className="rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
              >
                Search Top-5
              </button>
            </div>

            {matches.length > 0 && (
              <div className="space-y-2" data-testid="pgvector-search-results">
                {matches.map((m) => (
                  <div key={m.document_id} className="rounded-lg border border-zinc-800 bg-black p-3 text-xs space-y-1.5">
                    <div className="flex items-center justify-between">
                      <span className="font-mono text-zinc-400">{m.external_id || m.document_id}</span>
                      <span className="rounded bg-red-600/20 px-2 py-0.5 font-mono text-red-300">
                        score {(m.score * 100).toFixed(1)}%
                      </span>
                    </div>
                    <p className="text-zinc-200">{m.content}</p>
                    <div className="h-1 w-full overflow-hidden rounded-full bg-zinc-900">
                      <div className="h-full bg-red-600" style={{ width: `${Math.max(4, Math.min(100, m.score * 100))}%` }} />
                    </div>
                  </div>
                ))}
              </div>
            )}

            {pgSQL && (
              <div className="space-y-1 pt-2">
                <div className="text-[11px] font-medium text-zinc-400">Generated Postgres pgvector + HNSW SQL</div>
                <pre
                  data-testid="pgvector-generated-sql"
                  className="overflow-x-auto rounded-lg border border-zinc-800 bg-black p-3 text-[11px] text-zinc-300"
                >
                  {pgSQL}
                </pre>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
