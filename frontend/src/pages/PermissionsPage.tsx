import { useCallback, useEffect, useState } from 'react';
import { Lock, Plus, Save, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { TableSkeleton } from '../components/Skeletons';
import { api } from '../lib/api';
import type { Department, Folder, User } from '../types/api';

interface EditableRule {
  subjectType: 'user' | 'department';
  subjectId: string;
  can_read: boolean;
  can_write: boolean;
  can_delete: boolean;
  can_manage: boolean;
}

export function PermissionsPage() {
  const [folders, setFolders] = useState<Folder[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [depts, setDepts] = useState<Department[]>([]);
  const [selectedFolderId, setSelectedFolderId] = useState('');
  const [rules, setRules] = useState<EditableRule[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  const loadFolderPerms = useCallback(async (folderId: string) => {
    if (!folderId) return;
    try {
      const res = await api.getFolderPermissions(folderId);
      setRules(
        (res.permissions ?? []).map((p) => ({
          subjectType: p.user_id ? 'user' : 'department',
          subjectId: p.user_id ?? p.department_id ?? '',
          can_read: p.can_read,
          can_write: p.can_write,
          can_delete: p.can_delete,
          can_manage: p.can_manage,
        }))
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed loading folder permissions');
    }
  }, []);

  useEffect(() => {
    (async () => {
      try {
        const [fRes, uRes, dRes] = await Promise.all([
          api.listFolders({ all: true }),
          api.listUsers(),
          api.listDepartments(),
        ]);
        const fList = fRes.folders ?? [];
        setFolders(fList);
        setUsers(uRes.users ?? []);
        setDepts(dRes.departments ?? []);
        if (fList.length > 0) {
          setSelectedFolderId(fList[0].id);
          await loadFolderPerms(fList[0].id);
        }
      } catch (err) {
        toast.error(err instanceof Error ? err.message : 'Failed loading permissions data');
      } finally {
        setLoading(false);
      }
    })();
  }, [loadFolderPerms]);

  const handleFolderChange = async (fid: string) => {
    setSelectedFolderId(fid);
    await loadFolderPerms(fid);
  };

  const addRule = () => {
    const defaultUser = users.find((u) => !u.roles.includes('admin')) ?? users[0];
    setRules((prev) => [
      ...prev,
      {
        subjectType: defaultUser ? 'user' : 'department',
        subjectId: defaultUser?.id ?? depts[0]?.id ?? '',
        can_read: true,
        can_write: false,
        can_delete: false,
        can_manage: false,
      },
    ]);
  };

  const handleSave = async () => {
    if (!selectedFolderId) return;
    setSaving(true);
    try {
      await api.setFolderPermissions(
        selectedFolderId,
        rules.map((r) => ({
          user_id: r.subjectType === 'user' ? r.subjectId : null,
          department_id: r.subjectType === 'department' ? r.subjectId : null,
          can_read: r.can_read,
          can_write: r.can_write,
          can_delete: r.can_delete,
          can_manage: r.can_manage,
        }))
      );
      toast.success('Folder permissions saved');
      await loadFolderPerms(selectedFolderId);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed saving permissions');
    } finally {
      setSaving(false);
    }
  };

  if (loading) return <TableSkeleton rows={5} />;

  return (
    <div className="space-y-6">
      <div>
        <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight text-[#242424]">
          <Lock className="h-5 w-5 text-[#5B5FC7]" />
          Permissions
        </h1>
        <p className="mt-0.5 text-xs text-[#616161]">
          Configure user and department access control lists enforced on the backend for every folder and file operation.
        </p>
      </div>

      <div className="space-y-5 rounded-xl border border-[#E1DFDD] bg-[#FAFAFA] p-5">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div className="w-full max-w-md">
            <label className="block text-xs font-medium text-[#424242]">Target folder</label>
            <select
              value={selectedFolderId}
              onChange={(e) => void handleFolderChange(e.target.value)}
              className="mt-1.5 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
            >
              {folders.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.name}
                </option>
              ))}
            </select>
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={addRule}
              disabled={!selectedFolderId}
              className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3.5 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
            >
              <Plus className="h-3.5 w-3.5" /> Add rule
            </button>
            <button
              type="button"
              disabled={saving || !selectedFolderId}
              onClick={() => void handleSave()}
              className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-4 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
            >
              <Save className="h-3.5 w-3.5" /> {saving ? 'Saving...' : 'Save ACL'}
            </button>
          </div>
        </div>

        {rules.length === 0 ? (
          <p className="rounded-xl border border-dashed border-[#D1D1D1] bg-white py-8 text-center text-xs text-[#616161]">
            No explicit grants on this folder (only administrators, folder owners, and inherited parent grants have access).
          </p>
        ) : (
          <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white">
            <table className="min-w-full divide-y divide-[#EDEBE9] text-sm">
              <thead className="bg-[#FAFAFA] text-left text-xs font-medium text-[#616161]">
                <tr>
                  <th className="px-3 py-2.5">Type</th>
                  <th className="px-3 py-2.5">Subject</th>
                  <th className="px-3 py-2.5 text-center">Read</th>
                  <th className="px-3 py-2.5 text-center">Write</th>
                  <th className="px-3 py-2.5 text-center">Delete</th>
                  <th className="px-3 py-2.5 text-center">Manage</th>
                  <th className="px-3 py-2.5 text-right">Remove</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#EDEBE9]">
                {rules.map((r, idx) => (
                  <tr key={idx} className="hover:bg-[#F5F5F5]">
                    <td className="px-3 py-2">
                      <select
                        value={r.subjectType}
                        onChange={(e) => {
                          const nextType = e.target.value as 'user' | 'department';
                          const firstId = nextType === 'user' ? users[0]?.id ?? '' : depts[0]?.id ?? '';
                          setRules((prev) =>
                            prev.map((item, i) =>
                              i === idx ? { ...item, subjectType: nextType, subjectId: firstId } : item
                            )
                          );
                        }}
                        className="rounded-md border border-[#C8C6C4] bg-white px-2.5 py-1 text-xs text-[#242424]"
                      >
                        <option value="user">User</option>
                        <option value="department">Department</option>
                      </select>
                    </td>
                    <td className="px-3 py-2">
                      <select
                        value={r.subjectId}
                        onChange={(e) =>
                          setRules((prev) =>
                            prev.map((item, i) => (i === idx ? { ...item, subjectId: e.target.value } : item))
                          )
                        }
                        className="rounded-md border border-[#C8C6C4] bg-white px-2.5 py-1 text-xs text-[#242424]"
                      >
                        {r.subjectType === 'user'
                          ? users.map((u) => (
                              <option key={u.id} value={u.id}>
                                {u.username} ({u.email})
                              </option>
                            ))
                          : depts.map((d) => (
                              <option key={d.id} value={d.id}>
                                {d.name}
                              </option>
                            ))}
                      </select>
                    </td>
                    {(['can_read', 'can_write', 'can_delete', 'can_manage'] as const).map((field) => (
                      <td key={field} className="px-3 py-2 text-center">
                        <input
                          type="checkbox"
                          checked={r[field]}
                          onChange={(e) =>
                            setRules((prev) =>
                              prev.map((item, i) =>
                                i === idx ? { ...item, [field]: e.target.checked } : item
                              )
                            )
                          }
                          className="h-4 w-4 rounded border-[#C8C6C4] text-[#5B5FC7]"
                        />
                      </td>
                    ))}
                    <td className="px-3 py-2 text-right">
                      <button
                        type="button"
                        onClick={() => setRules((prev) => prev.filter((_, i) => i !== idx))}
                        className="rounded p-1.5 text-rose-600 hover:bg-rose-50"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
