import React, { useCallback, useEffect, useState } from 'react';
import { Link, useOutletContext, useParams } from 'react-router-dom';
import * as Dialog from '@radix-ui/react-dialog';
import { ChevronRight, FolderPlus, LayoutGrid, List, Shield } from 'lucide-react';
import { toast } from 'sonner';
import { FileBrowser } from '../components/FileBrowser';
import type { LayoutOutletContext } from '../components/Layout';
import { TableSkeleton } from '../components/Skeletons';
import { UploadDropzone } from '../components/UploadDropzone';
import { api } from '../lib/api';
import type { Folder, FolderDetails } from '../types/api';

export function FolderDetailsPage() {
  const { id } = useParams<{ id: string }>();
  const { syncEpoch } = useOutletContext<LayoutOutletContext>();
  const [details, setDetails] = useState<FolderDetails | null>(null);
  const [allFolders, setAllFolders] = useState<Folder[]>([]);
  const [viewMode, setViewMode] = useState<'list' | 'grid'>('list');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [subName, setSubName] = useState('');
  const [creating, setCreating] = useState(false);

  const load = useCallback(async () => {
    if (!id) return;
    try {
      setError(null);
      const [det, all] = await Promise.all([api.getFolder(id), api.listFolders({ all: true })]);
      setDetails(det);
      setAllFolders(all.folders ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed loading folder');
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    setLoading(true);
    void load();
  }, [load, syncEpoch]);

  useEffect(() => {
    const hasPending = details?.files?.some(
      (f) => f.replication_status === 'pending' || f.archive_status === 'pending'
    );
    if (!hasPending) return;
    const timer = setTimeout(() => void load(), 1500);
    return () => clearTimeout(timer);
  }, [details, load]);

  const handleCreateSubfolder = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!id) return;
    setCreating(true);
    try {
      const res = await api.createFolder({ name: subName, parent_id: id });
      toast.success(`Subfolder "${res.folder.name}" created`);
      setSubName('');
      setCreateOpen(false);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed creating subfolder');
    } finally {
      setCreating(false);
    }
  };

  if (loading) return <TableSkeleton rows={6} />;
  if (error || !details) {
    return (
      <div className="rounded-xl border border-rose-200 bg-rose-50 p-6 text-sm text-rose-700">
        {error ?? 'Folder not found'}
      </div>
    );
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <nav className="flex flex-wrap items-center gap-1 text-lg font-semibold text-[#242424]">
            <Link to="/files" className="rounded px-1.5 py-0.5 text-[#616161] hover:bg-[#F5F5F5] hover:text-[#242424]">
              My files
            </Link>
            {details.breadcrumbs.map((bc, i) => {
              const isLast = i === details.breadcrumbs.length - 1;
              return (
                <React.Fragment key={bc.id}>
                  <ChevronRight className="h-4 w-4 text-[#707070]" />
                  <Link
                    to={`/folders/${bc.id}`}
                    className={`rounded px-1.5 py-0.5 hover:bg-[#F5F5F5] ${
                      isLast ? 'text-[#242424]' : 'text-[#616161]'
                    }`}
                  >
                    {bc.name}
                  </Link>
                </React.Fragment>
              );
            })}
          </nav>
          <div className="mt-1 flex flex-wrap items-center gap-3 px-1.5 text-xs text-[#616161]">
            <span>Owner: {details.folder.owner_username}</span>
            <span>·</span>
            <span className="inline-flex items-center gap-1">
              <Shield className="h-3.5 w-3.5 text-[#5B5FC7]" />
              {[
                details.permissions.can_read && 'Read',
                details.permissions.can_write && 'Write',
                details.permissions.can_delete && 'Delete',
                details.permissions.can_manage && 'Manage',
              ]
                .filter(Boolean)
                .join(', ')}
            </span>
          </div>
        </div>

        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-md border border-[#D1D1D1] bg-white p-0.5">
            <button
              type="button"
              onClick={() => setViewMode('list')}
              className={`rounded p-1.5 ${
                viewMode === 'list' ? 'bg-[#F2F3FC] text-[#5B5FC7]' : 'text-[#616161]'
              }`}
            >
              <List className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => setViewMode('grid')}
              className={`rounded p-1.5 ${
                viewMode === 'grid' ? 'bg-[#F2F3FC] text-[#5B5FC7]' : 'text-[#616161]'
              }`}
            >
              <LayoutGrid className="h-4 w-4" />
            </button>
          </div>
          {details.permissions.can_write && (
            <button
              type="button"
              onClick={() => setCreateOpen(true)}
              className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2]"
            >
              <FolderPlus className="h-4 w-4" />
              New subfolder
            </button>
          )}
        </div>
      </div>

      {details.permissions.can_write && id && <UploadDropzone folderId={id} onUploaded={load} />}

      <FileBrowser
        folders={details.subfolders ?? []}
        files={details.files ?? []}
        allFolders={allFolders}
        viewMode={viewMode}
        canWrite={details.permissions.can_write}
        canDelete={details.permissions.can_delete}
        onRefresh={load}
      />

      <Dialog.Root open={createOpen} onOpenChange={setCreateOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">
              New subfolder in {details.folder.name}
            </Dialog.Title>
            <form onSubmit={(e) => void handleCreateSubfolder(e)} className="mt-4 space-y-4">
              <input
                type="text"
                required
                autoFocus
                value={subName}
                onChange={(e) => setSubName(e.target.value)}
                placeholder="Subfolder name"
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setCreateOpen(false)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={creating}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  {creating ? 'Creating...' : 'Create'}
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  );
}
