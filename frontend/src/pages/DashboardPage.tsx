import { useCallback, useEffect, useState } from 'react';
import { Link, useOutletContext } from 'react-router-dom';
import {
  FileText,
  Folder as FolderIcon,
  HardDrive,
  RefreshCw,
  Search,
} from 'lucide-react';
import { toast } from 'sonner';
import { FileIcon } from '../components/FileIcon';
import type { LayoutOutletContext } from '../components/Layout';
import { CardGridSkeleton, TableSkeleton } from '../components/Skeletons';
import { StatusBadge } from '../components/StatusBadge';
import { useAuth } from '../context/AuthContext';
import { api } from '../lib/api';
import { formatBytes, formatDateTime } from '../lib/format';
import type { DashboardSummary, FileRecord, Folder } from '../types/api';

type TypeTab = 'all' | 'docs' | 'sheets' | 'pdf' | 'media';

export function DashboardPage() {
  const { isAdmin } = useAuth();
  const { syncEpoch, openNewFolderModal, openUploadModal } = useOutletContext<LayoutOutletContext>();
  const [data, setData] = useState<DashboardSummary | null>(null);
  const [folders, setFolders] = useState<Folder[]>([]);
  const [recentFiles, setRecentFiles] = useState<FileRecord[]>([]);
  const [activeTab, setActiveTab] = useState<TypeTab>('all');
  const [filterText, setFilterText] = useState('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [syncing, setSyncing] = useState(false);

  const load = useCallback(async () => {
    try {
      setError(null);
      const [dash, fldRes, fileRes] = await Promise.all([
        api.dashboard(),
        api.listFolders(),
        api.listFiles(),
      ]);
      setData(dash);
      setFolders(fldRes.folders ?? []);
      setRecentFiles(fileRes.files ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed loading Home');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, syncEpoch]);

  const handleSync = async () => {
    setSyncing(true);
    try {
      const res = await api.triggerSync();
      toast.success(res.run.summary);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Sync failed');
    } finally {
      setSyncing(false);
    }
  };

  const filteredFiles = recentFiles.filter((f) => {
    const q = filterText.trim().toLowerCase();
    if (q && !f.name.toLowerCase().includes(q) && !(f.owner_username ?? '').toLowerCase().includes(q)) {
      return false;
    }
    const lower = f.name.toLowerCase();
    if (activeTab === 'docs') return /\.(docx?|txt|md|rtf)$/.test(lower) || f.mime_type.startsWith('text/');
    if (activeTab === 'sheets') return /\.(csv|xlsx?|ods)$/.test(lower);
    if (activeTab === 'pdf') return lower.endsWith('.pdf') || f.mime_type.includes('pdf');
    if (activeTab === 'media') {
      return f.mime_type.startsWith('image/') || f.mime_type.startsWith('video/') || f.mime_type.startsWith('audio/');
    }
    return true;
  });

  if (loading) {
    return (
      <div className="space-y-6">
        <CardGridSkeleton count={3} />
        <TableSkeleton rows={5} />
      </div>
    );
  }

  if (error || !data) {
    return (
      <div className="rounded-xl border border-rose-200 bg-rose-50 p-6 text-sm text-rose-700">
        {error ?? 'Home data unavailable'}
      </div>
    );
  }

  const forYouItems = recentFiles.slice(0, 3);

  return (
    <div className="space-y-8">
      {/* "For you" OneDrive Hero Section */}
      <section>
        <div className="mb-3.5 flex flex-wrap items-center justify-between gap-3">
          <h1 className="text-lg font-semibold text-[#242424]">For you</h1>
          <div className="flex items-center gap-2">
            {isAdmin && (
              <button
                type="button"
                disabled={syncing}
                onClick={() => void handleSync()}
                className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3 py-1.5 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5] disabled:opacity-60"
              >
                <RefreshCw className={`h-3.5 w-3.5 text-[#5B5FC7] ${syncing ? 'animate-spin' : ''}`} />
                {syncing ? 'Syncing...' : 'Sync cluster'}
              </button>
            )}
          </div>
        </div>

        {forYouItems.length > 0 ? (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
            {forYouItems.map((file) => (
              <div
                key={file.id}
                className="flex flex-col justify-between rounded-xl border border-[#E1DFDD] bg-white p-4 shadow-[0_1px_3px_rgba(0,0,0,0.06)] transition hover:shadow-md"
              >
                <div className="flex items-center gap-2.5">
                  <FileIcon mimeType={file.mime_type} filename={file.name} className="h-5 w-5 shrink-0" />
                  <span className="truncate text-sm font-semibold text-[#242424]" title={file.name}>
                    {file.name}
                  </span>
                </div>

                <div className="my-4 flex items-center justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="text-xs text-[#424242]">
                      {file.owner_username || 'You'} uploaded this
                    </div>
                    <div className="text-[11px] text-[#707070]">
                      {formatDateTime(file.updated_at)}
                    </div>
                    <div className="pt-1">
                      <StatusBadge status={file.replication_status} />
                    </div>
                  </div>
                  <div className="flex h-16 w-20 shrink-0 items-center justify-center rounded-lg border border-[#EDEBE9] bg-[#FAFAFA]">
                    <FileIcon mimeType={file.mime_type} filename={file.name} className="h-7 w-7" />
                  </div>
                </div>

                <div>
                  <Link
                    to={`/files/${file.id}/versions`}
                    className="inline-flex items-center justify-center rounded-md border border-[#D1D1D1] bg-white px-3.5 py-1 text-xs font-medium text-[#242424] transition hover:bg-[#F5F5F5]"
                  >
                    Open
                  </Link>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
            {(folders.slice(0, 3)).map((fld) => (
              <div
                key={fld.id}
                className="flex flex-col justify-between rounded-xl border border-[#E1DFDD] bg-white p-4 shadow-[0_1px_3px_rgba(0,0,0,0.06)] transition hover:shadow-md"
              >
                <div className="flex items-center gap-2.5">
                  <FolderIcon className="h-5 w-5 shrink-0 fill-[#FFB900] text-[#E79E00]" />
                  <span className="truncate text-sm font-semibold text-[#242424]">{fld.name}</span>
                </div>
                <div className="my-4 flex items-center justify-between gap-3">
                  <div className="space-y-1 text-xs text-[#616161]">
                    <div>Owner: {fld.owner_username}</div>
                    <div className="text-[11px] text-[#707070]">{formatDateTime(fld.updated_at)}</div>
                  </div>
                  <div className="flex h-14 w-16 items-center justify-center rounded-lg border border-[#EDEBE9] bg-[#FAFAFA]">
                    <FolderIcon className="h-7 w-7 fill-[#FFB900] text-[#E79E00]" />
                  </div>
                </div>
                <div>
                  <Link
                    to={`/folders/${fld.id}`}
                    className="inline-flex items-center justify-center rounded-md border border-[#D1D1D1] bg-white px-3.5 py-1 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                  >
                    Open
                  </Link>
                </div>
              </div>
            ))}
            {folders.length === 0 && (
              <div className="col-span-3 rounded-xl border border-dashed border-[#D1D1D1] bg-[#FAFAFA] p-6 text-center">
                <p className="text-sm font-medium text-[#242424]">Welcome to VaultSync OneDrive</p>
                <p className="mt-1 text-xs text-[#616161]">
                  Create a folder or upload a file to get started.
                </p>
                <div className="mt-3 flex justify-center gap-2">
                  <button
                    type="button"
                    onClick={openNewFolderModal}
                    className="rounded-md bg-[#5B5FC7] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#4F52B2]"
                  >
                    New folder
                  </button>
                  <button
                    type="button"
                    onClick={() => openUploadModal()}
                    className="rounded-md border border-[#D1D1D1] bg-white px-3.5 py-1.5 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                  >
                    Upload file
                  </button>
                </div>
              </div>
            )}
          </div>
        )}
      </section>

      {/* "Recent" Section with Pill Filter Tabs + Filter by name + OneDrive Table */}
      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="mr-2 text-lg font-semibold text-[#242424]">Recent</h2>
            {(
              [
                { id: 'all', label: 'All' },
                { id: 'docs', label: 'Word / Docs' },
                { id: 'sheets', label: 'Excel / CSV' },
                { id: 'pdf', label: 'PDF' },
                { id: 'media', label: 'Media' },
              ] as const
            ).map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex items-center gap-1.5 rounded-full border px-3.5 py-1 text-xs font-medium transition ${
                  activeTab === tab.id
                    ? 'border-[#5B5FC7] bg-[#F2F3FC] text-[#4F52B2]'
                    : 'border-[#E1DFDD] bg-white text-[#424242] hover:bg-[#F5F5F5]'
                }`}
              >
                {tab.id !== 'all' && <FileText className="h-3 w-3" />}
                {tab.label}
              </button>
            ))}
          </div>

          <div className="relative w-full max-w-[220px]">
            <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-[#707070]" />
            <input
              type="search"
              value={filterText}
              onChange={(e) => setFilterText(e.target.value)}
              placeholder="Filter by name or owner"
              className="w-full rounded-md border border-[#D1D1D1] bg-white py-1.5 pl-8 pr-2.5 text-xs text-[#242424] placeholder-[#707070] focus:border-[#5B5FC7] focus:outline-none"
            />
          </div>
        </div>

        <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white shadow-[0_1px_2px_rgba(0,0,0,0.03)]">
          <table className="min-w-full text-sm">
            <thead>
              <tr className="border-b border-[#EDEBE9] text-left text-xs font-medium text-[#616161]">
                <th className="px-4 py-3">Name</th>
                <th className="px-4 py-3">Modified</th>
                <th className="hidden px-4 py-3 sm:table-cell">Owner</th>
                <th className="px-4 py-3">Activity & Sync</th>
                <th className="px-4 py-3 text-right">Size</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#EDEBE9]">
              {filteredFiles.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-10 text-center text-xs text-[#616161]">
                    No recent files match the selected filter.
                  </td>
                </tr>
              ) : (
                filteredFiles.slice(0, 12).map((file) => (
                  <tr key={file.id} className="transition hover:bg-[#F5F5F5]">
                    <td className="px-4 py-3">
                      <Link
                        to={`/files/${file.id}/versions`}
                        className="flex items-center gap-3 text-[#242424] hover:text-[#4F52B2]"
                      >
                        <FileIcon mimeType={file.mime_type} filename={file.name} className="h-5 w-5 shrink-0" />
                        <div className="min-w-0">
                          <div className="truncate font-medium">{file.name}</div>
                          <div className="text-[11px] text-[#707070]">
                            {file.folder_name || 'My Files'}
                          </div>
                        </div>
                      </Link>
                    </td>
                    <td className="px-4 py-3 text-xs text-[#616161]">
                      {formatDateTime(file.updated_at)}
                    </td>
                    <td className="hidden px-4 py-3 text-xs text-[#424242] sm:table-cell">
                      {file.owner_username || '—'}
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <StatusBadge status={file.replication_status} />
                        <StatusBadge status={file.archive_status} />
                      </div>
                    </td>
                    <td className="px-4 py-3 text-right text-xs text-[#616161]">
                      {formatBytes(file.size_bytes)}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* Compact Distributed Storage Node Strip */}
      <section className="grid grid-cols-1 gap-3 border-t border-[#EDEBE9] pt-5 md:grid-cols-3">
        {(data.storage_servers ?? []).map((srv) => (
          <Link
            key={srv.id}
            to="/storage"
            className="flex items-center justify-between rounded-lg border border-[#E1DFDD] bg-[#FAFAFA] px-4 py-3 transition hover:bg-[#F5F5F5]"
          >
            <div className="flex items-center gap-3">
              <HardDrive className="h-4 w-4 text-[#0078D4]" />
              <div>
                <div className="text-xs font-semibold capitalize text-[#242424]">
                  {srv.role} Storage
                </div>
                <div className="text-[11px] text-[#616161]">
                  {srv.region} · {srv.latency_ms} ms
                </div>
              </div>
            </div>
            <StatusBadge status={srv.status} />
          </Link>
        ))}
      </section>
    </div>
  );
}
