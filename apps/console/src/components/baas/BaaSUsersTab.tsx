"use client";

import React, { useState } from "react";
import { Ban, CheckCircle2, Trash2, UserPlus, Users } from "lucide-react";
import type { ProjectEndUser } from "@eco/shared-types";
import { baasApi } from "@/lib/baas-api";

interface Props {
  orgId: string;
  projectId: string;
  users: ProjectEndUser[];
  activeRawKey: string;
  onEndUserToken: (token: string) => void;
  onRefresh: () => Promise<void>;
}

export function BaaSUsersTab({
  orgId,
  projectId,
  users,
  activeRawKey,
  onEndUserToken,
  onRefresh,
}: Props) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("Secret123!");
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");

  const handleTestSignUp = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!email.trim()) return;
    setBusy(true);
    setError("");
    setNote("");
    try {
      const key = activeRawKey || baasApi.getDemoRawKey(projectId);
      const res = await baasApi.testEndUserSignUp(
        projectId,
        key,
        email.trim(),
        password,
        name.trim() || email.split("@")[0]
      );
      onEndUserToken(res.access_token);
      setNote(`Signed up ${res.user.email} — JWT loaded into Auto-REST Playground.`);
      setEmail("");
      setName("");
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to sign up end-user");
    } finally {
      setBusy(false);
    }
  };

  const handleToggleBan = async (u: ProjectEndUser) => {
    setBusy(true);
    setError("");
    try {
      await baasApi.toggleBanEndUser(orgId, projectId, u.id, !u.banned);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update user");
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async (userId: string) => {
    setBusy(true);
    setError("");
    try {
      await baasApi.deleteEndUser(orgId, projectId, userId);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to delete user");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-6">
      {error && (
        <div className="rounded-lg border border-red-500/40 bg-red-950/40 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}
      {note && (
        <div className="rounded-lg border border-emerald-500/40 bg-emerald-950/30 px-4 py-3 text-sm text-emerald-200">
          {note}
        </div>
      )}

      <form
        onSubmit={handleTestSignUp}
        className="rounded-xl border border-zinc-800 bg-zinc-950 p-5 space-y-4"
      >
        <div>
          <h3 className="text-base font-semibold text-white">Test End-User Sign-Up</h3>
          <p className="text-xs text-zinc-400">
            Creates a real project end-user via <code className="text-zinc-200">POST /api/v1/baas/{projectId}/auth/signup</code> (isolated from PopDeploy developer accounts).
          </p>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <input
            type="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="customer@yourapp.com"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          />
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Full name"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          />
          <input
            type="password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="Password (min 6 chars)"
            className="rounded-lg border border-zinc-800 bg-black px-3 py-2 text-sm text-white focus:border-red-500 focus:outline-none"
          />
          <button
            type="submit"
            disabled={busy}
            className="inline-flex items-center justify-center gap-2 rounded-lg bg-red-600 px-4 py-2 text-sm font-medium text-white hover:bg-red-500 disabled:opacity-50"
          >
            <UserPlus className="h-4 w-4" />
            Create End-User
          </button>
        </div>
      </form>

      <div className="rounded-xl border border-zinc-800 bg-zinc-950 overflow-hidden">
        <div className="border-b border-zinc-800 px-5 py-3 flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white flex items-center gap-2">
            <Users className="h-4 w-4 text-red-500" /> Project End-Users ({users.length})
          </h3>
          <span className="text-xs text-zinc-400">HS256 JWTs scoped to {projectId}</span>
        </div>
        <div className="divide-y divide-zinc-800/80">
          {users.length === 0 ? (
            <div className="px-5 py-6 text-sm text-zinc-400">
              No end-users registered in this project yet. Use the form above or <code className="text-zinc-200">popdeploy.auth.signUp()</code>.
            </div>
          ) : (
            users.map((u) => (
              <div key={u.id} className="px-5 py-3.5 flex items-center justify-between gap-4 flex-wrap">
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-sm font-medium text-white">{u.email}</span>
                    {u.name && <span className="text-xs text-zinc-400">({u.name})</span>}
                    {u.banned ? (
                      <span className="rounded bg-red-600/20 border border-red-500/40 px-2 py-0.5 text-[11px] text-red-300">
                        banned
                      </span>
                    ) : (
                      <span className="rounded bg-emerald-600/15 border border-emerald-500/30 px-2 py-0.5 text-[11px] text-emerald-300">
                        active
                      </span>
                    )}
                  </div>
                  <div className="text-xs font-mono text-zinc-500 mt-0.5">
                    ID: {u.id} • role: {u.role}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleToggleBan(u)}
                    className="inline-flex items-center gap-1.5 rounded-md border border-zinc-800 bg-black px-3 py-1.5 text-xs text-zinc-200 hover:border-zinc-600"
                  >
                    {u.banned ? <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" /> : <Ban className="h-3.5 w-3.5 text-red-400" />}
                    {u.banned ? "Unban" : "Ban"}
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleDelete(u.id)}
                    className="inline-flex items-center gap-1.5 rounded-md border border-zinc-800 bg-black px-3 py-1.5 text-xs text-zinc-300 hover:border-red-500/50 hover:text-red-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" /> Delete
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
