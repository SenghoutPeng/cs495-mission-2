import { useCallback, useEffect, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { ArrowLeft, Download, History, RotateCcw, ShieldCheck } from 'lucide-react';
import { toast } from 'sonner';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { TableSkeleton } from '../components/Skeletons';
import { StatusBadge } from '../components/StatusBadge';
import { api } from '../lib/api';
import { formatBytes, formatDateTime, shortHash } from '../lib/format';
import type { FileRecord, FileVersion } from '../types/api';

export function FileVersionsPage() {
  const { id } = useParams<{ id: string }>();
  const [file, setFile] = useState<FileRecord | null>(null);
  const [versions, setVersions] = useState<FileVersion[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [restoreTarget, setRestoreTarget] = useState<FileVersion | null>(null);
  const [restoring, setRestoring] = useState(false);

  const load = useCallback(async () => {
    if (!id) return;
    try {
      setError(null);
      const res = await api.listVersions(id);
      setFile(res.file);
      setVersions(res.versions ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed loading versions');
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleRestore = async () => {
    if (!id || !restoreTarget) return;
    setRestoring(true);
    try {
      const res = await api.restoreVersion(id, restoreTarget.id);
      toast.success(`Restored version v${restoreTarget.version_number} as v${res.file.current_version}`);
      setRestoreTarget(null);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Restore failed');
    } finally {
      setRestoring(false);
    }
  };

  if (loading) return <TableSkeleton rows={5} />;
  if (error || !file) {
    return (
      <div className="rounded-xl border border-rose-200 bg-rose-50 p-6 text-sm text-rose-700">
        {error ?? 'File not found'}
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div>
        <Link
          to={`/folders/${file.folder_id}`}
          className="inline-flex items-center gap-1.5 text-xs font-medium text-[#5B5FC7] hover:underline"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> Back to {file.folder_name || 'Folder'}
        </Link>
        <div className="mt-2 flex flex-wrap items-center justify-between gap-4">
          <div>
            <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight text-[#242424]">
              <History className="h-5 w-5 text-[#5B5FC7]" />
              Version history: {file.name}
            </h1>
            <p className="mt-1 text-xs text-[#616161]">
              Immutable snapshots stored on Archive Storage. Restoring creates a new current version without destroying past versions.
            </p>
          </div>
          {file.is_deleted && (
            <StatusBadge status="failed" label="Deleted in Live Storage (Archive Recoverable)" />
          )}
        </div>
      </div>

      <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white">
        <table className="min-w-full text-sm">
          <thead>
            <tr className="border-b border-[#EDEBE9] bg-[#FAFAFA] text-left text-xs font-medium text-[#616161]">
              <th className="px-4 py-3">Version</th>
              <th className="px-4 py-3">Operation</th>
              <th className="px-4 py-3">SHA-256 & Archive Location</th>
              <th className="px-4 py-3">Size</th>
              <th className="px-4 py-3">Actor & Timestamp</th>
              <th className="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#EDEBE9]">
            {versions.map((v) => {
              const isCurrent = !file.is_deleted && v.version_number === file.current_version;
              return (
                <tr key={v.id} className="transition hover:bg-[#F5F5F5]">
                  <td className="px-4 py-3 font-semibold text-[#242424]">
                    v{v.version_number}
                    {isCurrent && (
                      <span className="ml-2 rounded bg-[#F2F3FC] px-2 py-0.5 text-[10px] font-semibold text-[#4F52B2]">
                        Current
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3 capitalize text-[#424242]">
                    {v.operation_type.replace(/_/g, ' ')}
                  </td>
                  <td className="px-4 py-3">
                    <div className="font-mono text-xs text-[#242424]" title={v.sha256_checksum}>
                      {shortHash(v.sha256_checksum)}
                    </div>
                    <div className="mt-0.5 flex items-center gap-1 text-[11px] text-[#707070]">
                      <ShieldCheck className="h-3.5 w-3.5 text-emerald-600" />
                      <span>{v.archive_object_key}</span>
                      <span>({v.archive_verified ? 'Verified' : 'Pending'})</span>
                    </div>
                  </td>
                  <td className="px-4 py-3 text-[#424242]">{formatBytes(v.size_bytes)}</td>
                  <td className="px-4 py-3 text-xs text-[#616161]">
                    <div className="font-medium text-[#242424]">{v.performed_by_username}</div>
                    <div>{formatDateTime(v.created_at)}</div>
                  </td>
                  <td className="px-4 py-3 text-right">
                    <div className="inline-flex items-center gap-2">
                      <a
                        href={api.downloadVersionUrl(file.id, v.id)}
                        className="inline-flex items-center gap-1 rounded-md border border-[#D1D1D1] bg-white px-3 py-1.5 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                      >
                        <Download className="h-3.5 w-3.5" /> Download
                      </a>
                      {!isCurrent && (
                        <button
                          type="button"
                          onClick={() => setRestoreTarget(v)}
                          className="inline-flex items-center gap-1 rounded-md bg-[#5B5FC7] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#4F52B2]"
                        >
                          <RotateCcw className="h-3.5 w-3.5" /> Restore
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      <ConfirmDialog
        open={Boolean(restoreTarget)}
        onOpenChange={(o) => !o && setRestoreTarget(null)}
        busy={restoring}
        confirmLabel="Restore version"
        title={`Restore v${restoreTarget?.version_number} of "${file.name}"?`}
        description="This streams the verified snapshot from Archive Storage to Primary Storage as a new current version and replicates it to Secondary Storage. All historical versions remain preserved."
        onConfirm={handleRestore}
      />
    </div>
  );
}
