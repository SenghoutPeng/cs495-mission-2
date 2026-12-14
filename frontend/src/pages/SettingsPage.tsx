import React, { useState } from 'react';
import { BookOpen, KeyRound, User as UserIcon } from 'lucide-react';
import { toast } from 'sonner';
import { useAuth } from '../context/AuthContext';
import { api } from '../lib/api';

export function SettingsPage() {
  const { user } = useAuth();
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [saving, setSaving] = useState(false);

  const handlePasswordChange = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      await api.changePassword(currentPassword, newPassword);
      toast.success('Password updated successfully');
      setCurrentPassword('');
      setNewPassword('');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Password update failed');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-[#242424]">Settings</h1>
        <p className="mt-0.5 text-xs text-[#616161]">
          Manage your profile security and access Swagger / OpenAPI documentation.
        </p>
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <div className="rounded-xl border border-[#E1DFDD] bg-white p-6 shadow-xs">
          <div className="flex items-center gap-2 text-sm font-semibold text-[#242424]">
            <UserIcon className="h-4 w-4 text-[#5B5FC7]" />
            Profile summary
          </div>
          <dl className="mt-4 space-y-3 text-sm">
            <div className="flex justify-between">
              <dt className="text-[#616161]">Full Name</dt>
              <dd className="font-medium text-[#242424]">{user?.full_name}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-[#616161]">Username</dt>
              <dd className="font-mono text-[#424242]">{user?.username}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-[#616161]">Email</dt>
              <dd className="text-[#424242]">{user?.email}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-[#616161]">Department</dt>
              <dd className="text-[#424242]">{user?.department_name || 'None'}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-[#616161]">Roles</dt>
              <dd className="font-semibold capitalize text-[#4F52B2]">{user?.roles?.join(', ')}</dd>
            </div>
          </dl>

          <div className="mt-6 border-t border-[#EDEBE9] pt-4">
            <a
              href="/api/docs"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-2 rounded-md border border-[#D1D1D1] bg-white px-3.5 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
            >
              <BookOpen className="h-4 w-4 text-[#5B5FC7]" />
              Open interactive Swagger / OpenAPI docs
            </a>
          </div>
        </div>

        <div className="rounded-xl border border-[#E1DFDD] bg-white p-6 shadow-xs">
          <div className="flex items-center gap-2 text-sm font-semibold text-[#242424]">
            <KeyRound className="h-4 w-4 text-[#5B5FC7]" />
            Change password
          </div>
          <form onSubmit={(e) => void handlePasswordChange(e)} className="mt-4 space-y-4">
            <div>
              <label className="block text-xs font-medium text-[#424242]">Current password</label>
              <input
                type="password"
                required
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                className="mt-1.5 w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-[#424242]">New password (min 8 characters)</label>
              <input
                type="password"
                required
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                className="mt-1.5 w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
            </div>
            <button
              type="submit"
              disabled={saving}
              className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
            >
              {saving ? 'Updating...' : 'Update password'}
            </button>
          </form>
        </div>
      </div>
    </div>
  );
}
