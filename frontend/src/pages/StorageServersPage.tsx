import React, { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import * as Dialog from '@radix-ui/react-dialog';
import {
  ArrowDown,
  ArrowUp,
  Cloud,
  Database,
  HardDrive,
  Plus,
  RefreshCw,
  Shield,
} from 'lucide-react';
import { toast } from 'sonner';
import { FileIcon } from '../components/FileIcon';
import { CardGridSkeleton, TableSkeleton } from '../components/Skeletons';
import { StatusBadge } from '../components/StatusBadge';
import { useAuth } from '../context/AuthContext';
import { api } from '../lib/api';
import { formatBytes } from '../lib/format';
import type { FileRecord, StorageServer } from '../types/api';

export function StorageServersPage() {
  const { isAdmin } = useAuth();
  const [servers, setServers] = useState<StorageServer[]>([]);
  const [files, setFiles] = useState<FileRecord[]>([]);
  const [totalBytes, setTotalBytes] = useState(0);
  const [loading, setLoading] = useState(true);
  const [probing, setProbing] = useState(false);

  const [addOpen, setAddOpen] = useState(false);
  const [nodeRole, setNodeRole] = useState<'primary' | 'secondary' | 'archive'>('primary');
  const [nodeIP, setNodeIP] = useState('');
  const [sshUser, setSshUser] = useState('ubuntu');
  const [remoteDir, setRemoteDir] = useState('/srv/distributed-storage');
  const [bootstrapPassword, setBootstrapPassword] = useState('');
  const [bootstrapKey, setBootstrapKey] = useState('');
  const [apiPublicKey, setApiPublicKey] = useState('');
  const [savingNode, setSavingNode] = useState(false);

  const [typeFilter, setTypeFilter] = useState<'all' | 'documents' | 'media' | 'other'>('all');
  const [statusFilter, setStatusFilter] = useState<'all' | 'replicated' | 'pending' | 'failed'>('all');
  const [sortDesc, setSortDesc] = useState(true);

  const load = useCallback(async () => {
    try {
      const [srvRes, filesRes, dashRes] = await Promise.all([
        api.listStorageServers(),
        api.listFiles(),
        api.dashboard(),
      ]);
      setServers(srvRes.servers ?? []);
      setApiPublicKey(srvRes.api_public_key ?? '');
      setFiles(filesRes.files ?? []);
      setTotalBytes(dashRes.total_storage_bytes ?? 0);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed loading storage servers');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleProbe = async () => {
    setProbing(true);
    try {
      const res = await api.checkStorageHealth();
      setServers(res.servers ?? []);
      toast.success('Live storage health check completed');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Health probe failed');
    } finally {
      setProbing(false);
    }
  };

  const handleOnboardNode = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingNode(true);
    try {
      const res = await api.onboardStorageServer({
        role: nodeRole,
        ip: nodeIP,
        ssh_user: sshUser,
        remote_dir: remoteDir,
        bootstrap_password: bootstrapPassword || undefined,
        bootstrap_key: bootstrapKey.trim() || undefined,
      });
      setServers(res.servers ?? []);
      toast.success(
        bootstrapPassword || bootstrapKey.trim()
          ? `Copied API public key & onboarded ${res.server.role} node (${res.server.region})`
          : `Onboarded ${res.server.role} node (${res.server.region})`
      );
      setAddOpen(false);
      setNodeIP('');
      setBootstrapPassword('');
      setBootstrapKey('');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed onboarding storage node');
    } finally {
      setSavingNode(false);
    }
  };

  const filteredFiles = files
    .filter((f) => {
      if (statusFilter !== 'all' && f.replication_status !== statusFilter) return false;
      if (typeFilter === 'media') {
        return f.mime_type.startsWith('video/') || f.mime_type.startsWith('image/') || f.mime_type.startsWith('audio/');
      }
      if (typeFilter === 'documents') {
        return f.mime_type.startsWith('text/') || f.mime_type.includes('pdf') || f.mime_type.includes('json');
      }
      if (typeFilter === 'other') {
        return (
          !f.mime_type.startsWith('video/') &&
          !f.mime_type.startsWith('image/') &&
          !f.mime_type.startsWith('audio/') &&
          !f.mime_type.startsWith('text/') &&
          !f.mime_type.includes('pdf')
        );
      }
      return true;
    })
    .sort((a, b) => (sortDesc ? b.size_bytes - a.size_bytes : a.size_bytes - b.size_bytes));

  const roleNodeIcon = (role: string) => {
    if (role === 'primary') return <HardDrive className="h-5 w-5 text-[#0078D4]" />;
    if (role === 'secondary') return <Database className="h-5 w-5 text-[#107C41]" />;
    return <Shield className="h-5 w-5 text-[#CA5010]" />;
  };

  if (loading) {
    return (
      <div className="space-y-6">
        <CardGridSkeleton count={3} />
        <TableSkeleton rows={6} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-[#242424]">Storage</h1>
          <p className="mt-0.5 text-xs text-[#616161]">
            Distributed Primary, Secondary, and immutable Archive Linux storage nodes.
          </p>
        </div>
        <div className="flex items-center gap-2">
          {isAdmin && (
            <button
              type="button"
              onClick={() => setAddOpen(true)}
              className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2]"
            >
              <Plus className="h-3.5 w-3.5" /> Add / set SSH node
            </button>
          )}
          <button
            type="button"
            disabled={probing}
            onClick={() => void handleProbe()}
            className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3.5 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5] disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 text-[#5B5FC7] ${probing ? 'animate-spin' : ''}`} />
            {probing ? 'Checking...' : 'Check health'}
          </button>
        </div>
      </div>

      {/* Summary Strip */}
      <div className="flex flex-wrap items-center gap-8 rounded-xl border border-[#E1DFDD] bg-[#FAFAFA] p-5">
        <div className="flex items-center gap-3.5">
          <Cloud className="h-8 w-8 text-[#0078D4]" />
          <div>
            <div className="text-xs text-[#616161]">Total active used</div>
            <div className="text-2xl font-semibold text-[#242424]">{formatBytes(totalBytes)}</div>
          </div>
        </div>
        <div className="hidden h-10 w-px bg-[#E1DFDD] sm:block" />
        <div className="flex flex-wrap gap-8">
          {servers.map((srv) => (
            <div key={srv.id} className="space-y-1">
              <div className="flex items-center gap-2">
                {roleNodeIcon(srv.role)}
                <span className="text-xs font-semibold capitalize text-[#242424]">{srv.role}</span>
                <StatusBadge status={srv.status} />
              </div>
              <div className="text-xs text-[#424242]">
                {formatBytes(srv.used_bytes)} / {formatBytes(srv.total_bytes)}
              </div>
              <div className="text-[11px] text-[#707070]">
                {srv.region} · {srv.latency_ms} ms
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Node Disk Telemetry Cards */}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
        {servers.map((srv) => {
          const pct = srv.total_bytes > 0 ? Math.round((srv.used_bytes / srv.total_bytes) * 100) : 0;
          return (
            <div key={srv.id} className="rounded-xl border border-[#E1DFDD] bg-white p-4 shadow-xs">
              <div className="flex items-center justify-between text-xs">
                <span className="font-semibold text-[#242424]">{srv.name}</span>
                <span className="font-mono text-[#707070]">{srv.base_url}</span>
              </div>
              <div className="mt-3 h-1.5 w-full overflow-hidden rounded-full bg-[#EDEBE9]">
                <div
                  className={`h-full rounded-full ${srv.status === 'offline' ? 'bg-rose-600' : 'bg-[#5B5FC7]'}`}
                  style={{ width: `${Math.min(pct, 100)}%` }}
                />
              </div>
              <div className="mt-1.5 flex justify-between text-[11px] text-[#616161]">
                <span>{pct}% disk utilized</span>
                <span>{formatBytes(srv.free_bytes)} free</span>
              </div>
              {srv.last_error && (
                <p className="mt-2 truncate text-[11px] text-rose-600" title={srv.last_error}>
                  {srv.last_error}
                </p>
              )}
            </div>
          );
        })}
      </div>

      {/* Filters */}
      <div className="flex flex-wrap items-center gap-2">
        {(
          [
            { id: 'all', label: 'All types' },
            { id: 'documents', label: 'Documents' },
            { id: 'media', label: 'Media' },
            { id: 'other', label: 'Other' },
          ] as const
        ).map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => setTypeFilter(t.id)}
            className={`rounded-full border px-3.5 py-1 text-xs font-medium transition ${
              typeFilter === t.id
                ? 'border-[#5B5FC7] bg-[#F2F3FC] text-[#4F52B2]'
                : 'border-[#E1DFDD] bg-white text-[#424242] hover:bg-[#F5F5F5]'
            }`}
          >
            {t.label}
          </button>
        ))}

        <select
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value as typeof statusFilter)}
          className="ml-auto rounded-md border border-[#D1D1D1] bg-white px-3 py-1.5 text-xs text-[#242424]"
        >
          <option value="all">All sync statuses</option>
          <option value="replicated">Replicated</option>
          <option value="pending">Pending</option>
          <option value="failed">Failed</option>
        </select>
      </div>

      {/* Storage Breakdown Table */}
      <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white">
        <table className="min-w-full text-sm">
          <thead>
            <tr className="border-b border-[#EDEBE9] text-left text-xs font-medium text-[#616161]">
              <th className="px-4 py-3">Name</th>
              <th className="hidden px-4 py-3 sm:table-cell">Replication</th>
              <th className="px-4 py-3 text-right">
                <button
                  type="button"
                  onClick={() => setSortDesc((d) => !d)}
                  className="inline-flex items-center gap-1.5 hover:text-[#242424]"
                >
                  Storage used
                  {sortDesc ? (
                    <ArrowDown className="h-3.5 w-3.5 text-[#5B5FC7]" />
                  ) : (
                    <ArrowUp className="h-3.5 w-3.5 text-[#5B5FC7]" />
                  )}
                </button>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#EDEBE9]">
            {filteredFiles.length === 0 ? (
              <tr>
                <td colSpan={3} className="px-4 py-10 text-center text-xs text-[#616161]">
                  No active files match the selected filters.
                </td>
              </tr>
            ) : (
              filteredFiles.map((file) => (
                <tr key={file.id} className="transition hover:bg-[#F5F5F5]">
                  <td className="px-4 py-2.5">
                    <Link
                      to={`/files/${file.id}/versions`}
                      className="flex items-center gap-3 font-medium text-[#242424] hover:text-[#4F52B2]"
                    >
                      <FileIcon mimeType={file.mime_type} filename={file.name} className="h-5 w-5 shrink-0" />
                      <span className="truncate">{file.name}</span>
                    </Link>
                  </td>
                  <td className="hidden px-4 py-2.5 sm:table-cell">
                    <div className="flex items-center gap-1.5">
                      <StatusBadge status={file.replication_status} />
                      <StatusBadge status={file.archive_status} />
                    </div>
                  </td>
                  <td className="px-4 py-2.5 text-right text-xs font-medium text-[#424242]">
                    {formatBytes(file.size_bytes)}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {/* Onboard SSH Node Modal */}
      <Dialog.Root open={addOpen} onOpenChange={setAddOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Add / configure SSH storage node</Dialog.Title>
            <Dialog.Description className="mt-1 text-xs text-[#616161]">
              Enter the server IP address. Its geographical region is auto-detected automatically and accessed strictly over SSH (port 22).
            </Dialog.Description>
            <form onSubmit={(e) => void handleOnboardNode(e)} className="mt-4 space-y-3">
              <div>
                <label className="block text-xs font-medium text-[#424242]">Role</label>
                <select
                  value={nodeRole}
                  onChange={(e) => setNodeRole(e.target.value as typeof nodeRole)}
                  className="mt-1 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
                >
                  <option value="primary">Primary (Server #2)</option>
                  <option value="secondary">Secondary (Server #3)</option>
                  <option value="archive">Archive (Server #4)</option>
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium text-[#424242]">Server IP Address</label>
                <input
                  type="text"
                  required
                  placeholder="54.169.12.34"
                  value={nodeIP}
                  onChange={(e) => setNodeIP(e.target.value)}
                  className="mt-1 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium text-[#424242]">SSH User</label>
                  <input
                    type="text"
                    value={sshUser}
                    onChange={(e) => setSshUser(e.target.value)}
                    className="mt-1 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-[#424242]">Remote Storage Dir</label>
                  <input
                    type="text"
                    value={remoteDir}
                    onChange={(e) => setRemoteDir(e.target.value)}
                    className="mt-1 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424]"
                  />
                </div>
              </div>
              <div className="rounded-lg border border-[#E1DFDD] bg-[#FAF9F8] p-3 space-y-2.5">
                <div className="text-[11px] font-medium text-[#424242]">
                  Auto-copy API public key (optional one-time bootstrap)
                </div>
                <p className="text-[11px] text-[#616161]">
                  Provide a one-time SSH password or Lightsail <code className="rounded bg-white px-1">.pem</code> key so the API server copies its own public key to this node automatically (never saved). Leave blank if already installed.
                </p>
                <div>
                  <label className="block text-[11px] font-medium text-[#424242]">One-time SSH Password</label>
                  <input
                    type="password"
                    autoComplete="new-password"
                    placeholder="Optional"
                    value={bootstrapPassword}
                    onChange={(e) => setBootstrapPassword(e.target.value)}
                    className="mt-1 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-1.5 text-xs text-[#242424]"
                  />
                </div>
                <div>
                  <label className="block text-[11px] font-medium text-[#424242]">Or Bootstrap Private Key (.pem)</label>
                  <textarea
                    rows={2}
                    placeholder="-----BEGIN RSA PRIVATE KEY----- (optional)"
                    value={bootstrapKey}
                    onChange={(e) => setBootstrapKey(e.target.value)}
                    className="mt-1 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-1.5 font-mono text-[11px] text-[#242424]"
                  />
                </div>
                {apiPublicKey && (
                  <div>
                    <div className="flex items-center justify-between text-[11px] text-[#616161]">
                      <span>API Public Key (read-only)</span>
                      <button
                        type="button"
                        onClick={() => {
                          void navigator.clipboard.writeText(apiPublicKey);
                          toast.success('Copied API public key');
                        }}
                        className="font-medium text-[#5B5FC7] hover:underline"
                      >
                        Copy
                      </button>
                    </div>
                    <input
                      type="text"
                      readOnly
                      value={apiPublicKey}
                      className="mt-1 w-full rounded border border-[#E1DFDD] bg-white px-2 py-1 font-mono text-[10px] text-[#616161]"
                    />
                  </div>
                )}
              </div>
              <div className="flex justify-end gap-2 pt-3">
                <button
                  type="button"
                  onClick={() => setAddOpen(false)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={savingNode}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  {savingNode ? 'Connecting...' : 'Onboard node'}
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  );
}
