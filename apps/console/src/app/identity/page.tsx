"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Check, Minus, ShieldCheck, Trash2, UserPlus } from "lucide-react";
import type { MemberRecord, OrgRole } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { hasMinRole } from "@/lib/demo-data";
import { useConsole } from "@/components/ConsoleProvider";
import {
  ActionButton,
  ErrorBanner,
  Modal,
  RoleBadge,
  SkeletonTable,
} from "@/components/ui";

const ROLES: OrgRole[] = ["owner", "admin", "developer", "viewer"];

const PERMISSION_MATRIX = [
  { capability: "View orgs, projects, deployments, DBs, R2 buckets", viewer: true, developer: true, admin: true, owner: true },
  { capability: "Trigger & rollback deployments, manage R2 objects", viewer: false, developer: true, admin: true, owner: true },
  { capability: "Branch Postgres DBs & run Upgrade Engine preflights", viewer: false, developer: true, admin: true, owner: true },
  { capability: "Create/delete projects, R2 buckets, DBs & apply upgrades", viewer: false, developer: false, admin: true, owner: true },
  { capability: "Invite & manage non-owner organization members", viewer: false, developer: false, admin: true, owner: true },
  { capability: "Assign/transfer owner role & delete organization", viewer: false, developer: false, admin: false, owner: true },
];

export default function IdentityPage() {
  const { activeOrg, activeRole, notify, handleError } = useConsole();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [members, setMembers] = useState<MemberRecord[]>([]);
  const [busyUserId, setBusyUserId] = useState<string | null>(null);

  const [inviteOpen, setInviteOpen] = useState(false);
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [role, setRole] = useState<OrgRole>("developer");
  const [submitting, setSubmitting] = useState(false);

  const canManage = hasMinRole(activeRole, "admin");

  const load = useCallback(async () => {
    if (!activeOrg) return;
    setLoading(true);
    setError(null);
    try {
      setMembers(await apiClient.listMembers(activeOrg.id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load organization members");
    } finally {
      setLoading(false);
    }
  }, [activeOrg]);

  useEffect(() => {
    load();
  }, [load]);

  const handleInvite = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeOrg) return;
    setSubmitting(true);
    try {
      const added = await apiClient.addMember(activeOrg.id, {
        email: email.trim(),
        name: name.trim(),
        role,
      });
      setMembers((prev) => {
        const exists = prev.some((m) => m.user_id === added.user_id);
        return exists ? prev.map((m) => (m.user_id === added.user_id ? added : m)) : [...prev, added];
      });
      setInviteOpen(false);
      setEmail("");
      setName("");
      notify("Member added", "success", added.email + " (" + added.role + ")");
    } catch (err) {
      handleError(err, "Invite failed");
    } finally {
      setSubmitting(false);
    }
  };

  const handleRoleChange = async (member: MemberRecord, nextRole: OrgRole) => {
    if (!activeOrg || member.role === nextRole) return;
    setBusyUserId(member.user_id);
    try {
      const updated = await apiClient.updateMemberRole(activeOrg.id, member.user_id, nextRole);
      setMembers((prev) => prev.map((m) => (m.user_id === updated.user_id ? updated : m)));
      notify("Role updated", "success", member.email + " is now " + nextRole);
    } catch (err) {
      handleError(err, "Role update rejected");
    } finally {
      setBusyUserId(null);
    }
  };

  const handleRemove = async (member: MemberRecord) => {
    if (!activeOrg) return;
    setBusyUserId(member.user_id);
    try {
      await apiClient.removeMember(activeOrg.id, member.user_id);
      setMembers((prev) => prev.filter((m) => m.user_id !== member.user_id));
      notify("Member removed", "info", member.email);
    } catch (err) {
      handleError(err, "Remove failed");
    } finally {
      setBusyUserId(null);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-zinc-100">Identity & Access (RBAC)</h1>
          <p className="mt-1 text-xs text-zinc-400">
            Manage organization memberships and enforce least-privilege roles across all ECO control-plane endpoints.
          </p>
        </div>
        <ActionButton onClick={() => setInviteOpen(true)}>
          <UserPlus className="h-3.5 w-3.5" />
          Invite Member
        </ActionButton>
      </div>

      {error && <ErrorBanner message={error} onRetry={load} />}

      {loading ? (
        <SkeletonTable rows={4} />
      ) : (
        <div className="overflow-x-auto rounded-xl border border-[#27272a] bg-[#111113]">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-[#27272a] bg-zinc-950/60 font-mono text-[11px] uppercase text-zinc-400">
              <tr>
                <th className="px-5 py-3">Member</th>
                <th className="px-5 py-3">Current Role</th>
                <th className="px-5 py-3">Change Role</th>
                <th className="px-5 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#27272a]">
              {members.map((m) => (
                <tr key={m.user_id} className="hover:bg-zinc-900/40">
                  <td className="px-5 py-4">
                    <p className="font-medium text-zinc-100">{m.name}</p>
                    <p className="font-mono text-[11px] text-zinc-400">{m.email}</p>
                  </td>
                  <td className="px-5 py-4">
                    <RoleBadge role={m.role} />
                  </td>
                  <td className="px-5 py-4">
                    <select
                      aria-label={"Role for " + m.email}
                      disabled={busyUserId === m.user_id || !canManage}
                      value={m.role}
                      onChange={(e) => handleRoleChange(m, e.target.value as OrgRole)}
                      className="rounded-md border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 focus:border-emerald-500 focus:outline-none disabled:opacity-50"
                    >
                      {ROLES.map((r) => (
                        <option key={r} value={r}>
                          {r}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className="px-5 py-4 text-right">
                    <ActionButton
                      size="sm"
                      variant="danger"
                      disabled={!canManage}
                      loading={busyUserId === m.user_id}
                      onClick={() => handleRemove(m)}
                    >
                      <Trash2 className="h-3 w-3" />
                      Remove
                    </ActionButton>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Role Permissions Matrix */}
      <div className="overflow-x-auto rounded-xl border border-[#27272a] bg-[#111113]">
        <div className="flex items-center gap-2 border-b border-[#27272a] px-5 py-3.5">
          <ShieldCheck className="h-4 w-4 text-emerald-400" />
          <h2 className="text-sm font-semibold text-zinc-100">Role Permissions Matrix</h2>
        </div>
        <table className="w-full text-left text-xs">
          <thead className="border-b border-[#27272a] bg-zinc-950/60 font-mono text-[11px] uppercase text-zinc-400">
            <tr>
              <th className="px-5 py-3">Capability</th>
              <th className="px-4 py-3 text-center">Viewer</th>
              <th className="px-4 py-3 text-center">Developer</th>
              <th className="px-4 py-3 text-center">Admin</th>
              <th className="px-4 py-3 text-center">Owner</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#27272a]">
            {PERMISSION_MATRIX.map((row) => (
              <tr key={row.capability}>
                <td className="px-5 py-3 text-zinc-300">{row.capability}</td>
                {[row.viewer, row.developer, row.admin, row.owner].map((allowed, idx) => (
                  <td key={idx} className="px-4 py-3 text-center">
                    {allowed ? (
                      <Check className="mx-auto h-4 w-4 text-emerald-400" />
                    ) : (
                      <Minus className="mx-auto h-4 w-4 text-zinc-700" />
                    )}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Modal
        open={inviteOpen}
        title="Invite Organization Member"
        description="Assign an RBAC role in the active organization."
        onClose={() => setInviteOpen(false)}
      >
        <form onSubmit={handleInvite} className="space-y-4 text-xs">
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Email Address</label>
            <input
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="engineer@acmecloud.dev"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Display Name</label>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Asha Juma"
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 text-zinc-100 focus:border-emerald-500 focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block font-medium text-zinc-300">Role</label>
            <select
              value={role}
              onChange={(e) => setRole(e.target.value as OrgRole)}
              className="w-full rounded-lg border border-[#27272a] bg-zinc-950 px-3 py-2 font-mono text-zinc-100 focus:border-emerald-500 focus:outline-none"
            >
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {r}
                </option>
              ))}
            </select>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <ActionButton variant="secondary" onClick={() => setInviteOpen(false)}>Cancel</ActionButton>
            <ActionButton type="submit" loading={submitting}>Add Member</ActionButton>
          </div>
        </form>
      </Modal>
    </div>
  );
}
