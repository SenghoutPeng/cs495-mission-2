import React, { useCallback, useEffect, useState } from 'react';
import { useOutletContext, useSearchParams } from 'react-router-dom';
import * as Dialog from '@radix-ui/react-dialog';
import { FileUp, FolderPlus, LayoutGrid, List, Search, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { FileBrowser } from '../components/FileBrowser';
import type { LayoutOutletContext } from '../components/Layout';
import { TableSkeleton } from '../components/Skeletons';
import { api } from '../lib/api';
import type { FileRecord, Folder } from '../types/api';

export function FilesPage() {
  const { syncEpoch, openUploadModal } = useOutletContext<LayoutOutletContext>();
  const [searchParams, setSearchParams] = useSearchParams();
  const initialQuery = searchParams.get('q') ?? '';
  const initialDeleted = searchParams.get('deleted') === '1';

  const [folders, setFolders] = useState<Folder[]>([]);
  const [allFolders, setAllFolders] = useState<Folder[]>([]);
  const [files, setFiles] = useState<FileRecord[]>([]);
  const [search, setSearch] = useState(initialQuery);
  const [includeDeleted, setIncludeDeleted] = useState(initialDeleted);
  const [viewMode, setViewMode] = useState<'list' | 'grid'>('list');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [newFolderName, setNewFolderName] = useState('');
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    setSearch(searchParams.get('q') ?? '');
    setIncludeDeleted(searchParams.get('deleted') === '1');
  }, [searchParams]);

  const load = useCallback(async () => {
    try {
      setError(null);
      const [rootRes, allRes, filesRes] = await Promise.all([
        api.listFolders({ search }),
        api.listFolders({ all: true }),
        api.listFiles({ search, include_deleted: includeDeleted }),
      ]);
      setFolders(includeDeleted ? [] : rootRes.folders ?? []);
      setAllFolders(allRes.folders ?? []);
      const fileList = filesRes.files ?? [];
      setFiles(includeDeleted ? fileList.filter((f) => f.is_deleted) : fileList);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed loading My files');
    } finally {
      setLoading(false);
    }
  }, [search, includeDeleted]);

  useEffect(() => {
    void load();
  }, [load, syncEpoch]);

  const handleCreateFolder = async (e: React.FormEvent) => {
    e.preventDefault();
    setCreating(true);
    try {
      const res = await api.createFolder({ name: newFolderName });
      toast.success(`Folder "${res.folder.name}" created across all 3 storage servers`);
      setNewFolderName('');
      setCreateOpen(false);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed creating folder');
    } finally {
      setCreating(false);
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-xl font-semibold tracking-tight text-[#242424]">
          {includeDeleted ? 'Recycle bin (Archive Recoverable)' : 'My files'}
        </h1>
        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-md border border-[#D1D1D1] bg-white p-0.5">
            <button
              type="button"
              onClick={() => setViewMode('list')}
              className={`rounded p-1.5 transition ${
                viewMode === 'list' ? 'bg-[#F2F3FC] text-[#5B5FC7]' : 'text-[#616161] hover:text-[#242424]'
              }`}
              title="List view"
            >
              <List className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => setViewMode('grid')}
              className={`rounded p-1.5 transition ${
                viewMode === 'grid' ? 'bg-[#F2F3FC] text-[#5B5FC7]' : 'text-[#616161] hover:text-[#242424]'
              }`}
              title="Tiles view"
            >
              <LayoutGrid className="h-4 w-4" />
            </button>
          </div>
          <button
            type="button"
            onClick={() => openUploadModal()}
            className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3.5 py-2 text-xs font-medium text-[#242424] shadow-xs transition hover:bg-[#F5F5F5]"
          >
            <FileUp className="h-4 w-4 text-[#0078D4]" />
            Upload file
          </button>
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-3.5 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-[#4F52B2]"
          >
            <FolderPlus className="h-4 w-4" />
            New folder
          </button>
        </div>
      </div>

      {/* Filter & Search Chip Row */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <button
          type="button"
          onClick={() => {
            const next = !includeDeleted;
            setIncludeDeleted(next);
            const sp = new URLSearchParams(searchParams);
            if (next) sp.set('deleted', '1');
            else sp.delete('deleted');
            setSearchParams(sp, { replace: true });
          }}
          className={`inline-flex items-center gap-2 rounded-full border px-3.5 py-1 text-xs font-medium transition ${
            includeDeleted
              ? 'border-[#5B5FC7] bg-[#F2F3FC] text-[#4F52B2]'
              : 'border-[#E1DFDD] bg-white text-[#424242] hover:bg-[#F5F5F5]'
          }`}
        >
          <Trash2 className="h-3.5 w-3.5" />
          {includeDeleted ? 'Showing deleted files (Archive)' : 'Show Recycle bin / deleted'}
        </button>

        <div className="relative w-full max-w-xs md:hidden">
          <Search className="pointer-events-none absolute left-3 top-2 h-4 w-4 text-[#707070]" />
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter by name..."
            className="w-full rounded-md border border-[#D1D1D1] bg-white py-1.5 pl-9 pr-3 text-xs text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
          />
        </div>
      </div>

      {loading ? (
        <TableSkeleton rows={6} />
      ) : error ? (
        <div className="rounded-xl border border-rose-200 bg-rose-50 p-5 text-sm text-rose-700">
          {error}
        </div>
      ) : (
        <FileBrowser
          folders={folders}
          files={files}
          allFolders={allFolders}
          viewMode={viewMode}
          onRefresh={load}
        />
      )}

      <Dialog.Root open={createOpen} onOpenChange={setCreateOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Create a folder</Dialog.Title>
            <Dialog.Description className="mt-1 text-xs text-[#616161]">
              Creates the folder metadata in PostgreSQL and provisions it on Primary, Secondary, and Archive storage.
            </Dialog.Description>
            <form onSubmit={(e) => void handleCreateFolder(e)} className="mt-4 space-y-4">
              <input
                type="text"
                required
                autoFocus
                value={newFolderName}
                onChange={(e) => setNewFolderName(e.target.value)}
                placeholder="Private folder"
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] placeholder-[#707070] focus:border-[#5B5FC7] focus:outline-none"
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
