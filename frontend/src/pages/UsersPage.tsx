import React, { useCallback, useEffect, useState } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { Building2, Trash2, UserPlus } from 'lucide-react';
import { toast } from 'sonner';
import { TableSkeleton } from '../components/Skeletons';
import { StatusBadge } from '../components/StatusBadge';
import { api } from '../lib/api';
import type { Department, User } from '../types/api';

export function UsersPage() {
  const [users, setUsers] = useState<User[]>([]);
  const [depts, setDepts] = useState<Department[]>([]);
  const [loading, setLoading] = useState(true);

  const [userOpen, setUserOpen] = useState(false);
  const [deptOpen, setDeptOpen] = useState(false);

  const [email, setEmail] = useState('');
  const [username, setUsername] = useState('');
  const [fullName, setFullName] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState('user');
  const [deptId, setDeptId] = useState('');

  const [deptName, setDeptName] = useState('');
  const [deptDesc, setDeptDesc] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const load = useCallback(async () => {
    try {
      const [uRes, dRes] = await Promise.all([api.listUsers(), api.listDepartments()]);
      setUsers(uRes.users ?? []);
      setDepts(dRes.departments ?? []);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed loading users');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleCreateUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      await api.createUser({
        email,
        username,
        full_name: fullName,
        password,
        role,
        department_id: deptId || null,
      });
      toast.success(`Created user ${username}`);
      setUserOpen(false);
      setEmail('');
      setUsername('');
      setFullName('');
      setPassword('');
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Create user failed');
    } finally {
      setSubmitting(false);
    }
  };

  const handleCreateDept = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      await api.createDepartment({ name: deptName, description: deptDesc });
      toast.success(`Created department ${deptName}`);
      setDeptOpen(false);
      setDeptName('');
      setDeptDesc('');
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Create department failed');
    } finally {
      setSubmitting(false);
    }
  };

  const handleToggleActive = async (u: User) => {
    try {
      await api.updateUser(u.id, { is_active: !u.is_active });
      toast.success(`${u.username} ${u.is_active ? 'deactivated' : 'activated'}`);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Update failed');
    }
  };

  const handleDeleteUser = async (u: User) => {
    try {
      await api.deleteUser(u.id);
      toast.success(`Removed/deactivated ${u.username}`);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Delete failed');
    }
  };

  if (loading) return <TableSkeleton rows={5} />;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-[#242424]">Users & Departments</h1>
          <p className="mt-0.5 text-xs text-[#616161]">
            Manage VaultSync accounts, role assignments, and department memberships.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setDeptOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3.5 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
          >
            <Building2 className="h-3.5 w-3.5" /> New department
          </button>
          <button
            type="button"
            onClick={() => setUserOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2]"
          >
            <UserPlus className="h-3.5 w-3.5" /> New user
          </button>
        </div>
      </div>

      <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white">
        <table className="min-w-full text-sm">
          <thead>
            <tr className="border-b border-[#EDEBE9] bg-[#FAFAFA] text-left text-xs font-medium text-[#616161]">
              <th className="px-4 py-3">User</th>
              <th className="px-4 py-3">Role</th>
              <th className="px-4 py-3">Department</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#EDEBE9]">
            {users.map((u) => (
              <tr key={u.id} className="transition hover:bg-[#F5F5F5]">
                <td className="px-4 py-3">
                  <div className="font-medium text-[#242424]">{u.full_name}</div>
                  <div className="text-xs text-[#616161]">
                    {u.username} · {u.email}
                  </div>
                </td>
                <td className="px-4 py-3 capitalize text-[#424242]">{u.roles?.join(', ')}</td>
                <td className="px-4 py-3 text-[#424242]">{u.department_name || '—'}</td>
                <td className="px-4 py-3">
                  <StatusBadge status={u.is_active ? 'healthy' : 'offline'} label={u.is_active ? 'Active' : 'Inactive'} />
                </td>
                <td className="px-4 py-3 text-right">
                  <div className="inline-flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => void handleToggleActive(u)}
                      className="rounded-md border border-[#D1D1D1] bg-white px-2.5 py-1 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                    >
                      {u.is_active ? 'Disable' : 'Enable'}
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDeleteUser(u)}
                      className="rounded p-1.5 text-rose-600 hover:bg-rose-50"
                      title="Delete user"
                    >
                      <Trash2 className="h-4 w-4" />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* Create User Modal */}
      <Dialog.Root open={userOpen} onOpenChange={setUserOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Create user</Dialog.Title>
            <form onSubmit={(e) => void handleCreateUser(e)} className="mt-4 space-y-3">
              <input
                type="text"
                required
                placeholder="Full name"
                value={fullName}
                onChange={(e) => setFullName(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
              <input
                type="text"
                required
                placeholder="Username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
              <input
                type="email"
                required
                placeholder="Email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
              <input
                type="password"
                required
                minLength={8}
                placeholder="Password (min 8 chars)"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
              <div className="grid grid-cols-2 gap-3">
                <select
                  value={role}
                  onChange={(e) => setRole(e.target.value)}
                  className="rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
                >
                  <option value="user">Normal User</option>
                  <option value="admin">Administrator</option>
                </select>
                <select
                  value={deptId}
                  onChange={(e) => setDeptId(e.target.value)}
                  className="rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
                >
                  <option value="">No Department</option>
                  {depts.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.name}
                    </option>
                  ))}
                </select>
              </div>
              <div className="flex justify-end gap-2 pt-3">
                <button
                  type="button"
                  onClick={() => setUserOpen(false)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={submitting}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  Create
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>

      {/* Create Dept Modal */}
      <Dialog.Root open={deptOpen} onOpenChange={setDeptOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Create department</Dialog.Title>
            <form onSubmit={(e) => void handleCreateDept(e)} className="mt-4 space-y-3">
              <input
                type="text"
                required
                placeholder="Department name"
                value={deptName}
                onChange={(e) => setDeptName(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424]"
              />
              <textarea
                placeholder="Description"
                value={deptDesc}
                onChange={(e) => setDeptDesc(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424]"
              />
              <div className="flex justify-end gap-2 pt-3">
                <button
                  type="button"
                  onClick={() => setDeptOpen(false)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={submitting}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  Create
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  );
}
